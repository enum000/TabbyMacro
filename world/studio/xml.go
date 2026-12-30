package main

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Чтение .rbxlx и .rbxmx, той же карты в текстовом виде.

// plain убирает то, на чём спотыкается разбор XML: управляющие знаки и битые буквы в чужих скриптах и именах.
func plain(b []byte) []byte {
	b = bytes.ToValidUTF8(b, []byte("?"))
	for _, bad := range []string{"\uFFFE", "\uFFFF"} {
		b = bytes.ReplaceAll(b, []byte(bad), []byte("?"))
	}
	for i, c := range b {
		if c < ' ' && c != '\n' && c != '\t' && c != '\r' {
			b[i] = ' '
		}
	}
	return b
}

type sharedKey string

func readXML(b []byte) (*Item, error) {
	d := xml.NewDecoder(bytes.NewReader(plain(b)))
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	root := &Item{Class: "DataModel", Has: map[string]any{}}
	at, shared := root, map[string]string{}
	var waits []*Item
	seen := false
	for {
		tok, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch x := tok.(type) {
		case xml.StartElement:
			switch x.Name.Local {
			case "roblox":
				seen = true
			case "Item":
				k := &Item{Class: attr(x, "class"), Parent: at, Has: map[string]any{}}
				at.Kids = append(at.Kids, k)
				at = k
			case "Properties", "SharedStrings":
			case "SharedString":
				if attr(x, "md5") != "" {
					s, err := words(d)
					if err != nil {
						return nil, err
					}
					shared[attr(x, "md5")] = unbase(s[""])
					continue
				}
				fallthrough
			default:
				name := wanted[attr(x, "name")]
				if name == "" {
					if err := d.Skip(); err != nil {
						return nil, err
					}
					continue
				}
				v, err := value(d, x.Name.Local)
				if err != nil {
					return nil, fmt.Errorf("%s %s: %w", at.Class, name, err)
				}
				if v != nil {
					at.Has[name] = v
				}
				if _, ok := v.(sharedKey); ok {
					waits = append(waits, at)
				}
			}
		case xml.EndElement:
			if x.Name.Local == "Item" && at.Parent != nil {
				at = at.Parent
			}
		}
	}
	if !seen || at != root {
		return nil, errors.New("это не целый файл Roblox")
	}
	for _, i := range waits {
		for k, v := range i.Has {
			if s, ok := v.(sharedKey); ok {
				i.Has[k] = shared[string(s)]
			}
		}
	}
	return root, nil
}

func attr(x xml.StartElement, name string) string {
	for _, a := range x.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func unbase(s string) string {
	b, _ := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(s), ""))
	return string(b)
}

// words читает до конца элемента: свой текст под "" и текст вложенных элементов под их именами.
func words(d *xml.Decoder) (map[string]string, error) {
	out, in := map[string]string{}, []string{""}
	for {
		tok, err := d.Token()
		if err != nil {
			return nil, err
		}
		switch x := tok.(type) {
		case xml.StartElement:
			in = append(in, x.Name.Local)
		case xml.CharData:
			out[in[len(in)-1]] += string(x)
		case xml.EndElement:
			if in = in[:len(in)-1]; len(in) == 0 {
				return out, nil
			}
		}
	}
}

func value(d *xml.Decoder, kind string) (any, error) {
	w, err := words(d)
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(w[""])
	num := func(s string) (v float64) {
		s = strings.TrimSpace(s)
		x, e := strconv.ParseFloat(s, 64)
		if e != nil && err == nil {
			err = fmt.Errorf("число %q", s)
		}
		return x
	}
	switch kind {
	case "string", "ProtectedString":
		return w[""], nil
	case "BinaryString":
		return unbase(text), nil
	case "SharedString":
		return sharedKey(text), nil
	case "Content", "ContentId":
		return strings.TrimSpace(w["url"] + w["uri"]), nil
	case "bool":
		return text == "true", nil
	case "token":
		return int(num(text)), err
	case "float", "double":
		return num(text), err
	case "Vector3":
		return [3]float64{num(w["X"]), num(w["Y"]), num(w["Z"])}, err
	case "CoordinateFrame":
		f := Frame{At: [3]float64{num(w["X"]), num(w["Y"]), num(w["Z"])}}
		for i := range f.Rot {
			f.Rot[i] = num(w[fmt.Sprintf("R%d%d", i/3, i%3)])
		}
		return f, err
	}
	return nil, nil
}
