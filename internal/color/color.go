package color

import (
	"fmt"
	"os"

	"golang.org/x/term"
)

var enabled = term.IsTerminal(int(os.Stdout.Fd()))

func wrap(code, s string) string {
	if !enabled {
		return s
	}
	return fmt.Sprintf("\033[%sm%s\033[0m", code, s)
}

func Green(s string) string  { return wrap("32", s) }
func Red(s string) string    { return wrap("31", s) }
func Yellow(s string) string { return wrap("33", s) }
func Cyan(s string) string   { return wrap("36", s) }
func Bold(s string) string   { return wrap("1", s) }
func Dim(s string) string    { return wrap("2", s) }
