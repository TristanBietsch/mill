package errs

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxCauses is how many cause levels Human shows (spec §29.2).
const maxCauses = 3

// Human renders err in the §29.2 text shape, without a trailing newline. An
// err with no *Error in its chain renders as M0001 with err as the cause.
func Human(err error) string { return render("error", err) }

// Warning renders err like Human, headed warning[Mxxxx] (spec §29.2). It
// never decides an exit code.
func Warning(err error) string { return render("warning", err) }

func render(kind string, err error) string {
	e := coded(err)
	var b strings.Builder
	b.WriteString(kind + "[" + e.Code + "]: " + e.Message)
	writePosition(&b, e.Where)

	for _, n := range e.Notes {
		b.WriteString("\n  " + n)
	}

	causes := causeChain(e.Cause)
	for i, c := range causes {
		if i == maxCauses {
			b.WriteString("\n  … " + strconv.Itoa(len(causes)-maxCauses) + " more")
			break
		}
		b.WriteString("\n  caused by: " + c.text)
		if c.code != "" {
			b.WriteString("   [" + c.code + "]")
		}
	}
	if len(e.Suggestions) > 0 {
		b.WriteString("\n  did you mean  " + strings.Join(e.Suggestions, ", "))
	}
	help := append(append([]string(nil), e.Help...), "mill explain "+e.Code)
	b.WriteString("\n  help: " + strings.Join(help, "  ·  "))
	return b.String()
}

// writePosition writes the "┌─ file:line:col" block and the source line.
func writePosition(b *strings.Builder, w Where) {
	if w.File == "" {
		return
	}
	pos := w.File
	if w.Line > 0 {
		pos += ":" + strconv.Itoa(w.Line)
		if w.Col > 0 {
			pos += ":" + strconv.Itoa(w.Col)
		}
	}
	// The gutter is 3 columns wide: bars and the corner sit in column 4.
	b.WriteString("\n   ┌─ " + pos)
	if w.Line > 0 && w.Source != "" {
		num := strconv.Itoa(w.Line)
		if len(num) < 2 {
			num = " " + num
		}
		b.WriteString("\n   │\n" + num + " │ " + w.Source + "\n   │")
		if w.Col > 0 {
			b.WriteString(" " + caretLine(w.Source, w.Col, w.Span))
		}
	}
}

// caretLine is the text after the gutter bar: the source line's prefix up to
// col with every rune but a tab as one space (so tabs line up), then one ^
// per rune of the span, cut at the end of the line. col and span are bytes.
func caretLine(src string, col, span int) string {
	start := min(col-1, len(src))
	end := min(start+max(span, 1), len(src))
	var b strings.Builder
	for _, r := range src[:start] {
		if r == '\t' {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	b.WriteString(strings.Repeat("^", max(utf8.RuneCountInString(src[start:end]), 1)))
	return b.String()
}

type causeLine struct{ text, code string }

// causeChain flattens a cause chain, outermost first. An *Error contributes
// its message and code and the walk goes on to its own cause; any other
// error contributes its full text and ends the walk, since that text already
// includes whatever it wraps.
func causeChain(err error) []causeLine {
	var out []causeLine
	for err != nil {
		e, ok := err.(*Error) //nolint:errorlint // only a direct *Error is a level; wrapped text is terminal
		if !ok {
			out = append(out, causeLine{text: err.Error()})
			break
		}
		out = append(out, causeLine{text: e.Message, code: e.Code})
		err = e.Cause
	}
	return out
}

// Object is the §29.3 error object: what --json prints, and what the wire
// protocol and run events carry. Field order is the spec's.
type Object struct {
	Code        string   `json:"code"`
	Class       Class    `json:"class"`
	Message     string   `json:"message"`
	Where       Where    `json:"where"`
	Suggestions []string `json:"suggestions"`
	Help        []string `json:"help"`
	Retryable   bool     `json:"retryable"`
	Cause       any      `json:"cause"` // *Object, plainCause or nil
	Docs        string   `json:"docs"`
}

// plainCause is a cause with no code: only its text is known.
type plainCause struct {
	Message string `json:"message"`
}

// JSON renders err as one line: {"error":{…}} in the §29.3 shape, without a
// trailing newline. An uncoded err is wrapped as M0001 first.
func JSON(err error) []byte {
	out, mErr := json.Marshal(struct {
		Error *Object `json:"error"`
	}{ToObject(coded(err))})
	if mErr != nil {
		// Every field is a string, number or bool: Marshal cannot fail.
		panic("errs: " + mErr.Error())
	}
	return out
}

// ToObject converts e to its §29.3 object.
func ToObject(e *Error) *Object {
	o := &Object{
		Code: e.Code, Class: e.Class, Message: e.Message, Where: e.Where,
		Suggestions: orEmpty(e.Suggestions), Help: orEmpty(e.Help),
		Retryable: e.Retryable, Docs: "mill explain " + e.Code,
	}
	switch c := e.Cause.(type) { //nolint:errorlint // see causeChain
	case nil:
	case *Error:
		o.Cause = ToObject(c)
	default:
		o.Cause = plainCause{c.Error()}
	}
	return o
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// coded returns the first *Error in err's chain, or err wrapped as M0001.
func coded(err error) *Error {
	if e, ok := As(err); ok {
		return e
	}
	return Internal(err)
}
