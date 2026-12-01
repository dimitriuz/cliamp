#!/bin/sh
# Pre-deploy acceptance for per-track sample rates. Runs an isolated cliamp
# (its own HOME, config directory and socket) against an ALSA device and reads
# what the kernel says the hardware runs at for each track. It never touches a
# running cliamp. The default device is the Loopback card, which nothing else
# listens to.
#
# usage: acceptance.sh [cliamp-binary] [alsa-device] [proc-hw_params-glob]
set -u

BIN=${1:-$HOME/build/cliamp-new}
DEV=${2:-hw:CARD=Loopback,DEV=0}
HWPARAMS=${3:-/proc/asound/card0/pcm0p/sub*/hw_params}

ROOT=/tmp/cliamp-test
FIX=$ROOT/fixtures
TESTHOME=$ROOT/home
mkdir -p "$FIX" "$TESTHOME"

pass=0
fail=0
report() { # name expected got
    if [ "$2" = "$3" ]; then
        printf 'PASS  %-34s rate %s\n' "$1" "$3"
        pass=$((pass + 1))
    else
        printf 'FAIL  %-34s want %s, got %s\n' "$1" "$2" "$3"
        fail=$((fail + 1))
    fi
}

mkfix() { # name rate bits fmt-args...
    name=$1 rate=$2 bits=$3
    shift 3
    [ -f "$FIX/$name" ] && return 0
    ffmpeg -v error -y -f lavfi -i "sine=frequency=440:duration=20:sample_rate=$rate" \
        -metadata "title=$name" "$@" "$FIX/$name" || echo "could not make $name"
}

mkfix r44100.flac 44100 16 -c:a flac -sample_fmt s16
mkfix r48000.flac 48000 24 -c:a flac -sample_fmt s32 -bits_per_raw_sample 24
mkfix r96000.flac 96000 24 -c:a flac -sample_fmt s32 -bits_per_raw_sample 24
mkfix r192000.flac 192000 24 -c:a flac -sample_fmt s32 -bits_per_raw_sample 24
mkfix r352800.flac 352800 24 -c:a flac -sample_fmt s32 -bits_per_raw_sample 24
mkfix r48000.m4a 48000 16 -c:a aac -b:a 192k

# Run the client/daemon with an isolated environment.
cl() {
    HOME=$TESTHOME XDG_CONFIG_HOME=$TESTHOME/.config XDG_DATA_HOME=$TESTHOME/.local/share \
        XDG_STATE_HOME=$TESTHOME/.local/state XDG_CACHE_HOME=$TESTHOME/.cache \
        "$@"
}

hw_rate() { # first open Loopback playback substream's rate
    for f in $HWPARAMS; do
        if [ "$(cat "$f" 2>/dev/null)" != "closed" ]; then
            sed -n 's/^rate: \([0-9]*\).*/\1/p' "$f"
            return
        fi
    done
    echo closed
}

hw_format() {
    for f in $HWPARAMS; do
        if [ "$(cat "$f" 2>/dev/null)" != "closed" ]; then
            sed -n 's/^format: //p' "$f"
            return
        fi
    done
}

stop_daemon() {
    if [ -n "${PID:-}" ]; then
        kill "$PID" 2>/dev/null
        # Wait until it is really gone: the next run must not find its socket.
        n=0
        while kill -0 "$PID" 2>/dev/null && [ "$n" -lt 100 ]; do
            sleep 0.1
            n=$((n + 1))
        done
        kill -9 "$PID" 2>/dev/null
        wait "$PID" 2>/dev/null
    fi
    PID=
    sleep 1
}

# env execs the binary, so $! is the daemon itself and kill reaches it.
start_daemon() { # files...
    env HOME=$TESTHOME XDG_CONFIG_HOME=$TESTHOME/.config XDG_DATA_HOME=$TESTHOME/.local/share \
        XDG_STATE_HOME=$TESTHOME/.local/state XDG_CACHE_HOME=$TESTHOME/.cache \
        "$BIN" --daemon --auto-play --bitperfect --bitperfect-device "$DEV" "$@" \
        >"$ROOT/daemon.log" 2>&1 &
    PID=$!
    sleep 3
    if ! kill -0 "$PID" 2>/dev/null; then
        echo "      daemon did not start: $(tail -1 "$ROOT/daemon.log")"
    fi
}

trap 'stop_daemon' EXIT INT TERM

echo "== A: one file per run (device $DEV)"
for f in r44100.flac r48000.flac r96000.flac r192000.flac r48000.m4a; do
    want=${f#r}
    want=${want%%.*}
    start_daemon "$FIX/$f"
    report "$f" "$want" "$(hw_rate)"
    echo "      format: $(hw_format)"
    stop_daemon
done

echo "== B: a mixed queue, next between each (no gapless across rates)"
start_daemon "$FIX/r44100.flac" "$FIX/r96000.flac" "$FIX/r48000.flac" "$FIX/r192000.flac"
report "queue[0] 44.1k" 44100 "$(hw_rate)"
for pair in 96000 48000 192000; do
    cl "$BIN" next >/dev/null 2>&1
    sleep 2
    report "after next -> ${pair}" "$pair" "$(hw_rate)"
done

echo "== C: rapid next x5 across rates, then it must still answer and be at a valid rate"
cl "$BIN" prev >/dev/null 2>&1; cl "$BIN" prev >/dev/null 2>&1; cl "$BIN" prev >/dev/null 2>&1
sleep 2
for i in 1 2 3 4 5; do cl "$BIN" next >/dev/null 2>&1; done
sleep 3
if timeout 5 env HOME=$TESTHOME XDG_CONFIG_HOME=$TESTHOME/.config "$BIN" status >"$ROOT/status.txt" 2>&1; then
    printf 'PASS  %-34s %s\n' "daemon answers after rapid skips" "$(sed -n 's/^State: //p' "$ROOT/status.txt")"
    pass=$((pass + 1))
else
    printf 'FAIL  %-34s no answer in 5 s\n' "daemon answers after rapid skips"
    fail=$((fail + 1))
fi
echo "      device now at $(hw_rate) Hz, track: $(sed -n 's/^Track: //p' "$ROOT/status.txt")"

echo "== D: pause, next, play"
cl "$BIN" pause >/dev/null 2>&1; sleep 1
cl "$BIN" next >/dev/null 2>&1; sleep 1
cl "$BIN" play >/dev/null 2>&1; sleep 2
cl "$BIN" status 2>&1 | sed -n '1,2p' | sed 's/^/      /'
echo "      device now at $(hw_rate) Hz"
stop_daemon

echo "== E: a rate the device refuses (352.8 kHz on a 192 kHz card): visible, not silent"
start_daemon "$FIX/r352800.flac"
echo "      device: $(hw_rate) Hz; cliamp: $(cl "$BIN" status 2>&1 | sed -n '1p')"
grep -i -E "refus|resampl|unavailable|failed" "$ROOT/daemon.log" "$TESTHOME/.config/cliamp/cliamp.log" 2>/dev/null | head -5 | sed 's/^/      log: /'
stop_daemon

echo
echo "passed $pass, failed $fail"
[ "$fail" -eq 0 ]
