#!/bin/sh
# Container entrypoint: prepare the room, then hand over to neko's normal
# startup (supervisord).
#
# 1. Stream pipelines: every combination of a bitrate ladder, a set of
#    stream sizes and a set of x264 presets becomes a neko capture pipeline
#    with the id b<kbps>-s<percent>-<preset> (e.g. b2500-s100-veryfast).
#    Rooms pick one in their settings; neko only runs the pipelines someone
#    is watching, so offering many costs nothing. Override with
#    COZYCAST_STREAM_BITRATES (kbit/s), COZYCAST_STREAM_SCALES (percent of
#    the desktop size) and COZYCAST_X264_PRESETS (fastest first); the
#    default stream is COZYCAST_STREAM_BITRATE, COZYCAST_STREAM_SCALE and
#    COZYCAST_X264_PRESET. Or set NEKO_CAPTURE_VIDEO_PIPELINES yourself to
#    skip this.
#    Up to 4 frames wait for the encoder in a queue of ours: since 3.2 neko
#    keeps only one and drops the others, so on a busy machine every short
#    hold-up of the encoder cost frames.
#    The encoder is set up for pages that are scrolled, which x264's own
#    settings smear: a fast scroll moves the picture by 100 to 300 pixels per
#    frame, and x264 looks 16 pixels far, so it draws the whole page anew
#    every time and runs out of bits. Hence:
#    - pass=qual, quantizer: a fixed quality, and the bitrate only as the most
#      it may use. A fixed bitrate spends what a still page saved on a first
#      frame far better than needed, and the next ones go without.
#    - scenecut=0: no extra keyframe in the middle of a scroll, which x264
#      takes for a new scene.
#    - veryfast only: me=umh, merange, to look far enough to find the page
#      where it went. subme=1 and partitions=i4x4 (no blocks split for the
#      search) pay for it: without them a film takes three times the CPU. The
#      faster presets are there to save CPU, so they go without.
# 2. The room's neko admin token: supplied as COZYCAST_NEKO_TOKEN (directly,
#    or in COZYCAST_ENV_FILE written by the agent of a paired room), or
#    derived from COZYCAST_NEKO_SECRET and the room's name (COZYCAST_ROOM),
#    the same way the server does it
#    (config.NekoToken). neko runs as the desktop's user, so whoever holds
#    the remote can read neko's token; this way it is the token of this
#    room only, and the secret itself never reaches the desktop.
# 3. A one-time import of the old CozyCast room desktop (import-home.sh).
# 4. The desktop's user was "neko" once, with /home/neko as its home. A
#    desktop from then has that path in some of its settings (the panel's
#    folder menu, the places of the desktop icons); they are pointed at the
#    home folder's place now.
# 5. A container that was killed, not stopped, leaves the X server's lock
#    behind. It names a process id that another program may have now, and
#    the X server would not start: no desktop at all.
set -eu

stream_pipelines() {
    bitrates=${COZYCAST_STREAM_BITRATES:-1000 1500 2500 4000 6000 8000}
    scales=${COZYCAST_STREAM_SCALES:-100 75 67 50}
    bitrate=${COZYCAST_STREAM_BITRATE:-2500}
    scale=${COZYCAST_STREAM_SCALE:-100}
    preset=${COZYCAST_X264_PRESET:-veryfast}
    presets=${COZYCAST_X264_PRESETS:-ultrafast superfast veryfast}
    # The default bitrate, size and preset are always offered.
    case " $bitrates " in *" $bitrate "*) ;; *) bitrates="$bitrates $bitrate" ;; esac
    case " $scales " in *" $scale "*) ;; *) scales="$scales $scale" ;; esac
    case " $presets " in *" $preset "*) ;; *) presets="$presets $preset" ;; esac
    preferred=b$bitrate-s$scale-$preset

    ids="" json="" first="" found=""
    for b in $bitrates; do
        # With bits to spare a film gets more of them (lower is better), and
        # a page not found again costs less than looking further for it.
        quality=23 range=192
        [ "$b" -le 4000 ] || { quality=20; range=128; }
        for s in $scales; do
            size=""
            if [ "$s" != 100 ]; then
                # Even dimensions: x264 needs them for 4:2:0 video.
                size="\"width\": \"round(width * $s / 200) * 2\", \"height\": \"round(height * $s / 200) * 2\", "
            fi
            for p in $presets; do
                id="b$b-s$s-$p"
                x264="scenecut=0"
                [ "$p" != veryfast ] || x264="$x264:me=umh:merange=$range:subme=1:partitions=i4x4"
                [ -n "$first" ] || first=$id
                [ "$id" != "$preferred" ] || found=1
                json="$json${json:+, }\"$id\": {\"fps\": \"fps\", $size\"gst_prefix\": \"! queue max-size-buffers=4 max-size-time=0 max-size-bytes=0 ! video/x-raw,format=I420\", \
\"gst_encoder\": \"x264enc\", \"gst_params\": {\"threads\": 2, \"bitrate\": $b, \"pass\": \"qual\", \"quantizer\": $quality, \
\"option-string\": \"\\\"$x264\\\"\", \"key-int-max\": \"fps * 2\", \
\"byte-stream\": true, \"tune\": \"zerolatency\", \"speed-preset\": \"$p\"}, \
\"gst_suffix\": \"! video/x-h264,stream-format=byte-stream,profile=constrained-baseline\"}"
                ids="$ids${ids:+ }$id"
            done
        done
    done

    # neko's default stream is the first id; it must be one that exists.
    default=$first
    [ -z "$found" ] || default=$preferred
    ids="$default $(printf '%s\n' $ids | grep -vx "$default" | tr '\n' ' ')"

    NEKO_CAPTURE_VIDEO_CODEC=h264
    NEKO_CAPTURE_VIDEO_PIPELINES="{$json}"
    # Space separated: neko does not split this list on commas.
    NEKO_CAPTURE_VIDEO_IDS=${ids% }
    export NEKO_CAPTURE_VIDEO_CODEC NEKO_CAPTURE_VIDEO_PIPELINES NEKO_CAPTURE_VIDEO_IDS
    echo "entrypoint: $(printf '%s\n' $ids | wc -l) stream pipelines, default $default"
}

if [ -z "${NEKO_CAPTURE_VIDEO_PIPELINES:-}" ]; then
    stream_pipelines
fi

# A room on another computer (compose.node.yaml) gets its name and token
# from the agent, which fetches them from the server once paired.
if [ -n "${COZYCAST_ENV_FILE:-}" ]; then
    while [ ! -s "$COZYCAST_ENV_FILE" ]; do
        echo "entrypoint: waiting for the agent to pair with the server"
        sleep 5
    done
    set -a
    . "$COZYCAST_ENV_FILE"
    set +a
fi

if [ -n "${COZYCAST_NEKO_TOKEN:-}" ]; then
    NEKO_SESSION_API_TOKEN=$COZYCAST_NEKO_TOKEN
    export NEKO_SESSION_API_TOKEN
elif [ -n "${COZYCAST_NEKO_SECRET:-}" ]; then
    : "${COZYCAST_ROOM:?set COZYCAST_ROOM to the room's name in COZYCAST_ROOMS}"
    sum=$(printf 'cozycast-neko-token:%s:%s' "$COZYCAST_ROOM" "$COZYCAST_NEKO_SECRET" | sha256sum)
    NEKO_SESSION_API_TOKEN=${sum%% *}
    export NEKO_SESSION_API_TOKEN
    # Everything started from here on inherits the environment.
    unset sum
fi

# Neither credential source reaches the desktop processes.
unset COZYCAST_NEKO_SECRET COZYCAST_NEKO_TOKEN

/usr/local/bin/cozycast-import-home

# As the desktop's user, not root: a link that user put in the folder would
# otherwise have root rewrite, and give them, files of the system.
home=/home/$USER
if [ -d "$home/.config" ]; then
    # shellcheck disable=SC2016 # expanded by the inner shell
    setpriv --reuid "$USER" --regid "$USER" --init-groups sh -c '
        grep -rIl /home/neko "$1/.config" 2>/dev/null | while IFS= read -r file; do
            sed -i "s|/home/neko|$1|g" "$file" || true
        done' sh "$home"
fi

display=${DISPLAY:-:99}
display=${display#:}
rm -f "/tmp/.X${display%%.*}-lock"

exec "$@"
