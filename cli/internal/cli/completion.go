package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/theokayco/privatize/cli/internal/data"
)

// completeCommand is what the shell scripts below run when Tab is pressed; it isn't listed.
const completeCommand = "__complete"

const (
	zshScript = `#compdef privatize
_privatize() {
  local -a found
  local line
  while IFS= read -r line; do found+=("${line//:/\\:}"); done < <(privatize __complete "${(@)words[2,CURRENT]}" 2>/dev/null)
  found=("${(@)found/	/:}")
  if (( ${#found} )); then _describe privatize found; else _files; fi
}
if [ "${funcstack[1]}" = "_privatize" ]; then _privatize "$@"; else compdef _privatize privatize; fi
`
	bashScript = `_privatize() {
  local line
  COMPREPLY=()
  while IFS= read -r line; do COMPREPLY+=("${line%%$'\t'*}"); done < <(privatize __complete "${COMP_WORDS[@]:1:COMP_CWORD}" 2>/dev/null)
}
complete -o default -F _privatize privatize
`
	fishScript = `function __privatize_complete
  set -l words (commandline -opc) (commandline -ct)
  privatize __complete $words[2..-1] 2>/dev/null
end
complete -c privatize -a '(__privatize_complete)'
`
)

func (a *App) completion(args []string) int {
	f := a.newFlags("completion", "completion <zsh|bash|fish>",
		`Prints a small script that lets your shell finish privatize's commands, options and company names with Tab.
To turn it on, add one line to your shell's startup file, then open a new window:

  zsh (a Mac's own)   ~/.zshrc                      source <(privatize completion zsh)
  bash                ~/.bashrc                     source <(privatize completion bash)
  fish                ~/.config/fish/config.fish    privatize completion fish | source

In zsh, the line goes after "autoload -Uz compinit && compinit"; add that too if it isn't there.`,
		`  privatize completion zsh`)
	pos, code := a.parse(f, args)
	if code >= 0 {
		return code
	}
	if len(pos) != 1 {
		return a.usageError("completion", "say which shell: zsh, bash or fish")
	}
	script, ok := map[string]string{"zsh": zshScript, "bash": bashScript, "fish": fishScript}[pos[0]]
	if !ok {
		return a.usageError("completion", fmt.Sprintf("there's no script for %q; pick zsh, bash or fish", pos[0]))
	}
	fmt.Fprint(a.Out, script)
	return ExitOK
}

// complete prints what could come where the cursor is: a word and, after a tab, what it's for. words are the ones
// typed after privatize, the last being the one at the cursor (which may be empty).
func (a *App) complete(words []string) int {
	cur := ""
	if len(words) > 0 {
		cur = words[len(words)-1]
	}
	give := func(word, about string) {
		if strings.HasPrefix(word, cur) {
			fmt.Fprintf(a.Out, "%s\t%s\n", word, about)
		}
	}
	if len(words) < 2 {
		for _, c := range commands {
			give(c.name, c.summary)
		}
		return ExitOK
	}
	if strings.HasPrefix(cur, "-") {
		for _, fl := range commandFlags(words[0]) {
			give(fl[0], fl[1])
		}
		return ExitOK
	}
	if words[0] == "company" {
		if ix, _, err := data.Index(); err == nil {
			for _, c := range ix.Companies() {
				give(c.ID, c.Name)
			}
		}
		return ExitOK
	}
	for _, s := range subcommands[strings.Join(words[:len(words)-1], " ")] {
		give(s[0], s[1])
	}
	return ExitOK
}

var subcommands = map[string][][2]string{
	"count": {{"on", "Start counting in the background"}, {"off", "Stop, and remove what it kept"}, {"status", "Today's numbers and the totals"}},
	"block": {{"on", "Start blocking"}, {"off", "Stop, and put everything back"}, {"status", "What's blocked now"},
		{"update", "Use the newest lists"}, {"add", "Block one more address"}, {"page", "Show a page when a blocked site is opened"}},
	"block page": {{"on", "Show the page"}, {"off", "Don't, and delete its certificate"}, {"status", "Whether it's on"}},
	"completion": {{"zsh", ""}, {"bash", ""}, {"fish", ""}},
}

// commandFlags reads a command's options from its own help, so the two can't differ.
func commandFlags(name string) [][2]string {
	for _, c := range commands {
		if c.name != name {
			continue
		}
		var b bytes.Buffer
		c.run(&App{Out: &b, Err: io.Discard, In: strings.NewReader(""), Now: time.Now, ctx: context.Background()}, []string{"--help"})
		var out [][2]string
		_, opts, _ := strings.Cut(b.String(), "\nOptions:\n")
		for _, l := range strings.Split(opts, "\n") {
			if !strings.HasPrefix(l, "  --") {
				break
			}
			flag, _, _ := strings.Cut(strings.TrimSpace(l), " ")
			about := ""
			if len(l) > 25 {
				about = strings.TrimSpace(l[25:])
			}
			out = append(out, [2]string{flag, about})
		}
		return append(out, [2]string{"--help", "How to use it"})
	}
	return nil
}
