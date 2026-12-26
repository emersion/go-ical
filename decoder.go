package ical

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strings"
)

const maxComponentDepth = 1000

type lineDecoder struct {
	s string
}

func (ld *lineDecoder) decodeName() (string, error) {
	i := strings.IndexAny(ld.s, ";:")
	if i < 0 {
		return "", fmt.Errorf("ical: malformed content line: missing colon")
	} else if i == 0 {
		return "", fmt.Errorf("ical: malformed content line: empty property name")
	}

	name := strings.ToUpper(ld.s[:i])
	ld.s = ld.s[i:]
	return name, nil
}

func (ld *lineDecoder) empty() bool {
	return len(ld.s) == 0
}

func (ld *lineDecoder) peek() byte {
	return ld.s[0]
}

func (ld *lineDecoder) consume(c byte) bool {
	if ld.empty() || ld.peek() != c {
		return false
	}
	ld.s = ld.s[1:]
	return true
}

func (ld *lineDecoder) decodeParamValue() (string, error) {
	var v string
	if ld.consume('"') {
		for !ld.empty() && ld.peek() != '"' {
			v += ld.s[:1]
			ld.s = ld.s[1:]
		}

		if !ld.consume('"') {
			return "", fmt.Errorf("ical: malformed param value: unterminated quoted string")
		}
		if !ld.empty() && !strings.ContainsRune(";,:", rune(ld.peek())) {
			return "", fmt.Errorf("ical: malformed param value: unexpected character %q after quoted string", ld.peek())
		}
	} else {
	Loop:
		for !ld.empty() {
			switch c := ld.peek(); c {
			case '"':
				return "", fmt.Errorf("ical: malformed param value: illegal double-quote")
			case ';', ',', ':':
				break Loop
			default:
				v += ld.s[:1]
				ld.s = ld.s[1:]
			}
		}
	}

	return v, nil
}

func (ld *lineDecoder) decodeParam() (string, []string, error) {
	i := strings.IndexByte(ld.s, '=')
	if i < 0 {
		return "", nil, fmt.Errorf("ical: malformed param: missing equal sign")
	} else if i == 0 {
		return "", nil, fmt.Errorf("ical: malformed param: empty param name")
	}

	name := strings.ToUpper(ld.s[:i])
	ld.s = ld.s[i+1:]

	var values []string
Loop:
	for {
		value, err := ld.decodeParamValue()
		if err != nil {
			return "", nil, err
		}
		values = append(values, value)

		if ld.empty() {
			return "", nil, fmt.Errorf("ical: malformed param: expected colon")
		}
		switch c := ld.peek(); c {
		case ',':
			ld.s = ld.s[1:]
		case ';', ':':
			break Loop
		default:
			panic(fmt.Errorf("ical: unexpected character %q after decoding param value", c))
		}
	}

	return name, values, nil
}

func (ld *lineDecoder) decodeContentLine() (*Prop, error) {
	name, err := ld.decodeName()
	if err != nil {
		return nil, err
	}

	params := make(map[string][]string)
	for ld.consume(';') {
		paramName, paramValues, err := ld.decodeParam()
		if err != nil {
			return nil, err
		}
		params[paramName] = append(params[paramName], paramValues...)
	}

	if !ld.consume(':') {
		return nil, fmt.Errorf("ical: malformed property: expected colon")
	}

	return &Prop{
		Name:   name,
		Params: params,
		Value:  ld.s,
	}, nil
}

type Decoder struct {
	br         *bufio.Reader
	checkedBOM bool
}

func NewDecoder(r io.Reader) *Decoder {
	return &Decoder{br: bufio.NewReader(r)}
}

func (dec *Decoder) readLine() ([]byte, error) {
	var buf []byte
	for {
		line, isPrefix, err := dec.br.ReadLine()
		if err != nil {
			return nil, err
		}

		if !isPrefix && len(buf) == 0 {
			return line, err
		}

		buf = append(buf, line...)
		if !isPrefix {
			break
		}
	}
	return buf, nil
}

func (dec *Decoder) readContinuedLine() (string, error) {
	var sb strings.Builder

	l, err := dec.readLine()
	if err != nil {
		return "", err
	}
	sb.Write(l)

	for {
		r, _, err := dec.br.ReadRune()
		if err == io.EOF {
			break
		} else if err != nil {
			return "", err
		}

		if r != ' ' && r != '\t' {
			dec.br.UnreadRune()
			break
		}

		l, err := dec.readLine()
		if err != nil {
			return "", err
		}
		sb.Write(l)
	}

	return sb.String(), nil
}

func (dec *Decoder) decodeContentLine() (*Prop, error) {
	for {
		l, err := dec.readContinuedLine()
		if err != nil {
			return nil, err
		}
		if len(l) == 0 {
			continue
		}

		ld := lineDecoder{l}
		return ld.decodeContentLine()
	}
}

func (dec *Decoder) decodeComponentBody(name string, depth int) (*Component, error) {
	if depth > maxComponentDepth {
		return nil, fmt.Errorf("ical: exceeded max component depth")
	}

	var prop *Prop
	props := make(Props)
	var children []*Component
Loop:
	for {
		var err error
		prop, err = dec.decodeContentLine()
		if err != nil {
			return nil, err
		}

		switch prop.Name {
		case "BEGIN":
			child, err := dec.decodeComponentBody(strings.ToUpper(prop.Value), depth+1)
			if err != nil {
				return nil, err
			}
			children = append(children, child)
		case "END":
			break Loop
		default:
			props[prop.Name] = append(props[prop.Name], *prop)
		}
	}

	if prop.Name != "END" {
		panic("ical: expected END property")
	}
	if !strings.EqualFold(prop.Value, name) {
		return nil, fmt.Errorf("ical: malformed component: expected END property for %q, got %q", name, prop.Value)
	}

	return &Component{
		Name:     name,
		Props:    props,
		Children: children,
	}, nil
}

func (dec *Decoder) decodeComponent() (*Component, error) {
	prop, err := dec.decodeContentLine()
	if err != nil {
		return nil, err
	}
	if prop.Name != "BEGIN" {
		return nil, fmt.Errorf("ical: malformed component: expected BEGIN property, got %q", prop.Name)
	}

	return dec.decodeComponentBody(strings.ToUpper(prop.Value), 0)
}

// skipBOM discards a UTF-8 byte order mark at the very start of the stream.
// Some producers (e.g. Windows tools) prepend one to .ics files.
func (dec *Decoder) skipBOM() {
	if dec.checkedBOM {
		return
	}
	dec.checkedBOM = true

	if b, _ := dec.br.Peek(3); bytes.Equal(b, []byte("\xef\xbb\xbf")) {
		dec.br.Discard(3)
	}
}

func (dec *Decoder) Decode() (*Calendar, error) {
	dec.skipBOM()

	comp, err := dec.decodeComponent()
	if err != nil {
		return nil, err
	} else if comp.Name != CompCalendar {
		return nil, fmt.Errorf("ical: invalid toplevel component name: expected %q, got %q", CompCalendar, comp.Name)
	}

	return &Calendar{comp}, nil
}
