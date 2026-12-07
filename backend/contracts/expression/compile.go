package expression

import (
	"errors"
	html "html/template"
	"io"
	"maps"
	"strings"
	text "text/template"
)

type program interface{ Execute(io.Writer, any) error }

type message struct {
	fields map[string]string
	static map[string]string
}

type compiled struct {
	programs   map[string]program
	messages   map[Key]message
	parameters map[string]bool
}

var (
	errInvalid = errors.New("invalid expression resource")
	errLoad    = errors.New("could not load expression resource")
	errProgram = errors.New("invalid expression program")
	errInput   = errors.New("unknown expression key or parameter")
	errRender  = errors.New("could not render expression")
)

// Compile interprets a single resource, copying all owner-supplied maps before
// returning a concurrently usable view. The caller decides when to load it.
func Compile(resource Resource) (View, error) {
	if strings.TrimSpace(resource.ID) == "" || resource.Load == nil {
		return nil, errInvalid
	}
	d, err := load(resource)
	if err != nil {
		return nil, err
	}
	if len(d.Programs) == 0 || len(d.Messages) == 0 {
		return nil, errInvalid
	}
	c := &compiled{
		programs: make(map[string]program, len(d.Programs)), messages: make(map[Key]message, len(d.Messages)),
		parameters: make(map[string]bool, len(d.Parameters)),
	}
	staticPrograms := make(map[string]program)
	for _, key := range d.Parameters {
		if strings.TrimSpace(key) == "" || c.parameters[key] {
			return nil, errInvalid
		}
		c.parameters[key] = true
	}
	for name, source := range d.Programs {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(source.Body) == "" {
			return nil, errInvalid
		}
		// Both engines support checked map access, including keys unsuitable for dot notation.
		var p program
		if source.HTML {
			p, err = html.New("expression").Funcs(html.FuncMap{"index": field}).Option("missingkey=error").Parse(source.Body)
		} else {
			p, err = text.New("expression").Funcs(text.FuncMap{"index": field}).Option("missingkey=error").Parse(source.Body)
		}
		if err != nil {
			return nil, errProgram
		}
		if source.Static {
			staticPrograms[name] = p
		} else {
			c.programs[name] = p
		}
	}
	for key, fields := range d.Messages {
		if strings.TrimSpace(key.Locale) == "" || strings.TrimSpace(key.Name) == "" {
			return nil, errInvalid
		}
		sample := make(map[string]string, len(fields)+len(c.parameters))
		for k := range c.parameters {
			sample[k] = "value"
		}
		for k, v := range fields {
			if strings.TrimSpace(k) == "" || c.parameters[k] {
				return nil, errInvalid
			}
			sample[k] = v
		}
		// html/template also checks contextual escaping on first execution.
		for _, p := range c.programs {
			if p.Execute(io.Discard, sample) != nil {
				return nil, errProgram
			}
		}
		m := message{fields: maps.Clone(fields)}
		if len(staticPrograms) > 0 {
			m.static = make(map[string]string, len(staticPrograms))
			for name, p := range staticPrograms {
				var out strings.Builder
				if p.Execute(&out, fields) != nil {
					return nil, errProgram
				}
				m.static[name] = out.String()
			}
		}
		c.messages[key] = m
	}
	return c, nil
}

func load(resource Resource) (d Definition, err error) {
	defer func() {
		if recover() != nil {
			d, err = Definition{}, errLoad
		}
	}()
	d, err = resource.Load()
	if err != nil {
		return Definition{}, errLoad
	}
	return d, nil
}

func field(fields map[string]string, key string) (string, error) {
	v, ok := fields[key]
	if !ok {
		return "", errInput
	}
	return v, nil
}

func (c *compiled) Render(locale, name, program string, params map[string]string) (string, error) {
	m, known := c.messages[Key{Locale: locale, Name: name}]
	if !known {
		return "", errInput
	}
	for k := range params {
		if !c.parameters[k] {
			return "", errInput
		}
	}
	if out, ok := m.static[program]; ok {
		return out, nil
	}
	p := c.programs[program]
	if p == nil {
		return "", errInput
	}
	values := m.fields
	if len(params) > 0 {
		values = make(map[string]string, len(m.fields)+len(params))
		maps.Copy(values, m.fields)
		maps.Copy(values, params)
	}
	var out strings.Builder
	if p.Execute(&out, values) != nil {
		return "", errRender
	}
	return out.String(), nil
}
