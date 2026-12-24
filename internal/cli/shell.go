package cli

import (
	"strings"

	gw "github.com/sanm00/gitworkspace/internal/gitworkspace"
)

// Only the shell can change its own directory. Use plain paths as data,
// never as shell code. Noninteractive and explicitly scripted calls bypass
// the wrapper. An entered workspace is matched by path and immutable ID.
const navigation = `
gws() {
    local dest="" origin="" here id result arg index
    if [[ -n ${ZSH_VERSION:-} ]]; then
        emulate -L zsh
        setopt KSH_ARRAYS
    fi
    if [[ -t 0 && -t 1 ]]; then
        case "${1:-}" in
            new|use)
                for arg in "$@"; do
                    case "$arg" in
                        -h|--help|-n|--no-enter|--json|--print-path) command gws "$@"; return ;;
                    esac
                done
                dest=$(command gws "$@" --print-path) || return
                origin=$PWD
                builtin cd -- "$dest" || return
                GWS_DIRECTORY_STACK+=("$origin" "$dest")
                return ;;
            finish)
                index=-1
                if [[ -n ${GWS_DIRECTORY_STACK[0]:-} ]]; then
                    index=$(( ${#GWS_DIRECTORY_STACK[@]} - 2 ))
                fi
                if [[ $# == 1 && $index -ge 0 ]]; then
                    origin=${GWS_DIRECTORY_STACK[index]}
                    dest=${GWS_DIRECTORY_STACK[index+1]}
                fi
                if [[ -n $dest && -d $origin ]] &&
                   [[ $(command gws path 2>/dev/null) == "$dest" ]]; then
                    id=${dest##*/}
                    here=$PWD
                    builtin cd -- "$origin" || return
                    if [[ $(command gws path "$id" 2>/dev/null) != "$dest" ]]; then
                        builtin cd -- "$here" || return
                        return 1
                    fi
                    result=0
                    command gws finish "$id" || result=$?
                    if [[ -d "$here" ]]; then
                        builtin cd -- "$here" || return
                    else
                        GWS_DIRECTORY_STACK=("${GWS_DIRECTORY_STACK[@]:0:$index}")
                    fi
                    return "$result"
                fi ;;
        esac
    fi
    command gws "$@"
}
`

const bashCompletion = `
_gws_complete() {
    local word cur=${COMP_WORDS[COMP_CWORD]}
    COMPREPLY=()
    while IFS= read -r word; do
        [[ $word == "$cur"* ]] && COMPREPLY+=("$word")
    done < <(command gws _complete "${COMP_WORDS[1]}" "${COMP_WORDS[COMP_CWORD-1]}" "$COMP_CWORD")
}
complete -F _gws_complete gws
`
const zshCompletion = `
_gws_complete() {
    local -a replies
    replies=("${(@f)$(command gws _complete "$words[2]" "$words[CURRENT-1]" "$((CURRENT-1))")}")
    compadd -- "${replies[@]}"
}
if (( $+functions[compdef] )); then
    compdef _gws_complete gws
fi
`

func shellScript(shell string, init bool) (string, error) {
	var script string
	switch shell {
	case "bash":
		script = bashCompletion
	case "zsh":
		script = zshCompletion
	default:
		return "", invalid("choose bash or zsh")
	}
	if init {
		script = navigation + script
	}
	return strings.TrimSpace(script), nil
}

func complete(cmd, prev, position string) []string {
	if position == "1" {
		names := []string{"help", "st"}
		for _, group := range groups {
			for _, spec := range group.commands {
				names = append(names, spec.name)
			}
		}
		return names
	}
	if cmd == "init" || cmd == "completion" {
		return []string{"bash", "zsh"}
	}
	if cmd == "skill" {
		if position == "2" {
			return []string{"install"}
		}
		return nil
	}
	r, err := gw.OpenForDoctor(".")
	if err != nil {
		return nil
	}
	defer r.Close()
	switch prev {
	case "--into", "--base", "-b", "-t":
		return r.Branches()
	case "--continue", "--abort", "--verify":
		return r.ActiveIDs()
	}
	var names []string
	counts := map[string]int{}
	for _, w := range r.Spaces {
		counts[w.Name]++
	}
	for _, w := range r.Spaces {
		if counts[w.Name] == 1 && display(w.Name) == w.Name {
			names = append(names, w.Name)
		} else {
			names = append(names, w.ID)
		}
	}
	return names
}
