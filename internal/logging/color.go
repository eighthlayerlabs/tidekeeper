package logging

import (
	"bytes"
	"io"
)

// levelColors are the ANSI colours of each level token in text logs.
var levelColors = []struct{ token, colored []byte }{
	{[]byte(" level=error "), []byte(" level=\x1b[31merror\x1b[0m ")},
	{[]byte(" level=warn "), []byte(" level=\x1b[33mwarn\x1b[0m ")},
	{[]byte(" level=info "), []byte(" level=\x1b[36minfo\x1b[0m ")},
	{[]byte(" level=debug "), []byte(" level=\x1b[2mdebug\x1b[0m ")},
}

// colorLevels colours the level of each text record. slog writes a record
// in one call, so the token is never split.
type colorLevels struct{ w io.Writer }

func (c colorLevels) Write(p []byte) (int, error) {
	for _, l := range levelColors {
		if i := bytes.Index(p, l.token); i >= 0 {
			out := make([]byte, 0, len(p)+len(l.colored)-len(l.token))
			out = append(append(append(out, p[:i]...), l.colored...), p[i+len(l.token):]...)
			if _, err := c.w.Write(out); err != nil {
				return 0, err
			}
			return len(p), nil
		}
	}
	return c.w.Write(p)
}
