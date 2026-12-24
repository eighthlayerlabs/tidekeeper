# Sourced, hidden, at the start of every recording (docs/demos/README.md):
# a fresh harbor (registry state and usage snapshots), the prompt, the
# keeper's voice and the closing tide mark. Bash only; runs in the VHS image.

export PATH="/vhs/tmp/demos/bin:$PATH"
export TIDEKEEPER_LOG_LEVEL=error # logs go to stderr; the recordings show results
export TERM=xterm-256color
cd /vhs/tmp/demos/harbor || return

# Every recording starts from the same harbor: re-seeding restores any image
# a previous recording deleted (same content, same digests).
tk-seed >/dev/null 2>&1
cp snapshots/prod.json prod-usage.json
rm -f plan.json new.yaml new.setup.md

SKY=$'\e[38;2;125;211;252m'
SEA=$'\e[38;2;56;189;248m'
DEEP=$'\e[38;2;2;132;199m'
SAND=$'\e[38;2;253;230;138m'
FOAM=$'\e[38;2;224;242;254m'
DIM=$'\e[38;2;100;116;139m'
IT=$'\e[3m'
R=$'\e[0m'
PS1="\[$SKY\]harbor\[$R\] \[$SAND\]▸\[$R\] "

# say "text": the keeper speaks. Typed hidden by the tape; it erases its own
# command line, then writes the line like a typewriter in sand italics.
say() {
	local text="$1" cols lines i
	cols=$(tput cols)
	lines=$(((9 + 7 + ${#text} + cols - 1) / cols))
	printf '\e[%dA\r\e[J' "$lines"
	printf '%s%s≈ %s' "$SAND" "$IT" ""
	for ((i = 0; i < ${#text}; i++)); do
		printf '%s' "${text:i:1}"
		sleep 0.022
	done
	printf '%s\n' "$R"
}

# pixels ROW...: draw pixel art with half blocks (two pixel rows per text
# row). T, L, D are the cube's top, left and dark right faces; "." is sea.
pixels() {
	local -A col=([T]="125;211;252" [L]="2;132;199" [D]="7;89;133")
	local indent="$1" up lo x line e=$'\e'
	shift
	while (($# > 0)); do
		up=$1 lo=${2:-${1//?/.}}
		shift 2 || shift
		line=""
		for ((x = 0; x < ${#up}; x++)); do
			local a=${up:x:1} b=${lo:x:1}
			if [[ $a == . && $b == . ]]; then
				line+=" "
			elif [[ $a == . ]]; then
				line+="${e}[38;2;${col[$b]}m▄${e}[0m"
			elif [[ $b == . ]]; then
				line+="${e}[38;2;${col[$a]}m▀${e}[0m"
			else
				line+="${e}[38;2;${col[$a]}m${e}[48;2;${col[$b]}m▀${e}[0m"
			fi
		done
		printf '%s%s\n' "$indent" "$line"
	done
}

# tidemark: the closing card, the logo in a terminal.
tidemark() {
	printf '\e[1A\r\e[J\n'
	# The cube of docs/assets/logo.svg, sampled from its three faces.
	pixels "      " \
		"........TT........" \
		"......TTTTTT......" \
		"....TTTTTTTTTT...." \
		"..TTTTTTTTTTTTTT.." \
		"LTTTTTTTTTTTTTTTTD" \
		"LLLTTTTTTTTTTTTDDD" \
		"LLLLLTTTTTTTTDDDDD" \
		"LLLLLLLTTTTDDDDDDD" \
		"LLLLLLLLLDDDDDDDDD" \
		"LLLLLLLLLDDDDDDDDD" \
		"LLLLLLLLLDDDDDDDDD" \
		"LLLLLLLLLDDDDDDDDD" \
		".LLLLLLLLDDDDDDDD." \
		"...LLLLLLDDDDDD..." \
		".....LLLLDDDD....." \
		".......LLDD......."
	printf '    %s╺━━ ━━ ━━ ━━ ━━ ━━ ━━╸%s   %skept above the line%s   in use · protected · recent\n' "$SAND" "$R" "$FOAM" "$R"
	printf '    %s≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈≈%s   %swashed away below%s     only what nobody holds\n\n' "$SEA" "$R" "$FOAM" "$R"
	printf '    %stidekeeper%s %s· registry retention that never deletes what is in use%s\n' "$SKY" "$R" "$DIM" "$R"
}

clear
