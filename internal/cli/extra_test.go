package cli

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestExtraSubcommands(t *testing.T) {
	var got []string
	b := Binary{Name: "tk", Providers: []string{"oci"}, Extra: map[string]Extra{"init": {
		Summary: "assistant",
		Run: func(args []string, stdin io.Reader, stdout, _ io.Writer) int {
			in, _ := io.ReadAll(stdin)
			got = append(args, string(in))
			_, _ = io.WriteString(stdout, "ran")
			return 7
		},
	}}}
	var out bytes.Buffer
	rt := Runtime{Stdin: strings.NewReader("answers"), Stdout: &out, Stderr: &out}
	if code := RunWith(b, []string{"init", "-x"}, rt); code != 7 || strings.Join(got, ",") != "-x,answers" {
		t.Errorf("dispatch: %d %v", code, got)
	}
	out.Reset()
	RunWith(b, []string{"help"}, rt)
	if !strings.Contains(out.String(), "  init      assistant") {
		t.Errorf("usage lists the extra subcommand:\n%s", out.String())
	}
	out.Reset()
	if code := RunWith(Binary{Name: "tk"}, []string{"init"}, rt); code != ExitUsage {
		t.Errorf("binaries without it reject init: %d", code)
	}
}
