package tui

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var reColor *regexp.Regexp = regexp.MustCompile(`(<[^>]+>)`)

var colors = map[string]int{
	// Foreground
	"black":  30,
	"red":    31,
	"green":  32,
	"yellow": 33,
	"blue":   34,
	"purple": 35,
	"cyan":   36,
	"white":  37,
	// Background
	"bgBlack":  40,
	"bgRed":    41,
	"bgGreen":  42,
	"bgYellow": 43,
	"bgBlue":   44,
	"bgPurple": 45,
	"bgCyan":   46,
	"bgWhite":  47,
	// Bright Foreground
	"brightBlack":  90,
	"brightRed":    91,
	"brightGreen":  92,
	"brightYellow": 93,
	"brightBlue":   94,
	"brightPurple": 95,
	"brightCyan":   96,
	"brightWhite":  97,
	// Bright Background
	"bgBrightBlack":  100,
	"bgBrightRed":    101,
	"bgBrightGreen":  102,
	"bgBrightYellow": 103,
	"bgBrightBlue":   104,
	"bgBrightPurple": 105,
	"bgBrightCyan":   106,
	"bgBrightWhite":  107,
	// Properties
	"bold":          1,
	"italic":        3,
	"underline":     4,
	"strikethrough": 9,

	// Tema monocromo (ANSI de 4 bits, seguro para TTY sin entorno grafico)
	"mono":    97, // texto principal (blanco brillante)
	"monodim": 37, // texto atenuado / bordes (blanco)
	"monobg":  40, // fondo (negro)

	"reset": 0,
	"/":     0,
}

// colorCodes indexes colors by lowercase tag so a tag matches regardless of how
// it is written, while the colors table above stays readable in camelCase.
var colorCodes = func() map[string]int {
	index := make(map[string]int, len(colors))
	for name, code := range colors {
		index[strings.ToLower(name)] = code
	}

	return index
}()

// Colorize retorna una cadena con los colores y estilos ANSI aplicados ademas de realizar el formato de la funcion `fmt.Sprintf`
func Colorize(format string, a ...any) string {
	c := IsColor()
	txt := format
	out := reColor.ReplaceAllStringFunc(
		txt,
		func(s string) string {
			if c {
				sb := strings.Builder{}
				lowerKey := strings.ToLower(strings.Trim(s, " <>"))
				for v := range strings.SplitSeq(lowerKey, "+") {
					if value, ok := colorCodes[v]; ok {
						sb.WriteString(escapeSequence(value))
					}
				}
				return sb.String()
			}

			return ""
		},
	)

	return fmt.Sprintf(out, a...)
}

// escapeSequence retorna el codigo ANSI SGR que activa el color indicado
func escapeSequence(code int) string {
	return "\033[" + strconv.Itoa(code) + "m"
}

func IsColor() bool {
	_, ok := os.LookupEnv("NO_COLOR")

	return !ok
}
