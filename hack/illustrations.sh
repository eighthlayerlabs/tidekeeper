#!/usr/bin/env bash
# Draw the isometric diagrams (docs/illustrations/README.md): static SVGs and
# animated GIFs. Usage (through make): make illustrations [SCENE=name]
source "$(dirname "$0")/lib.sh"
require_dev
[[ -n "${TK_HOST_SRC:-}" ]] || die "TK_HOST_SRC unset: run through 'make illustrations'"

frames=tmp/illustrations
rm -rf "$frames"
# shellcheck disable=SC2086 # SCENE is an optional single word
python3 docs/illustrations/build.py --frames "$frames" ${SCENE:-}
for dir in "$frames"/*/; do
  name="$(basename "$dir")"
  info "rendering docs/assets/illustrations/${name}.gif"
  # librsvg rasterises each SVG frame. Dropping alpha (rgb24) lets the GIF
  # store only changed rectangles (13 MB -> 0.3 MB); flat art needs no dither.
  docker run --rm -v "${TK_HOST_SRC}":/w -w /w --entrypoint ffmpeg "$VHS_IMAGE" \
    -v error -y -framerate 12 -i "${dir}f%04d.svg" \
    -vf "format=rgb24,scale=1200:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=128:stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" \
    -gifflags +offsetting+transdiff -loop 0 "docs/assets/illustrations/${name}.gif"
done
ls -l docs/assets/illustrations/*.gif
