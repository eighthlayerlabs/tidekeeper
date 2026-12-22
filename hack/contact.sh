#!/usr/bin/env bash
# Contact sheets of the animated diagrams for review (run on the host after
# make illustrations): six frames per GIF in tmp/sheets/<name>.png
source "$(dirname "$0")/lib.sh"
img="$VHS_IMAGE"
mkdir -p tmp/sheets
docker run --rm -v "$PWD":/w -w /w --entrypoint bash "$img" -c '
for g in docs/assets/illustrations/*.gif; do n=$(basename "$g" .gif)
  d=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$g")
  ffmpeg -v error -y -i "$g" -vf "fps=6/$d,scale=800:-1,tile=2x3" -frames:v 1 "tmp/sheets/$n.png"
done'
ls tmp/sheets
