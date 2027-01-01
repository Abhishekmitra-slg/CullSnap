package actiongen

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Compare reads two golden files of the tools, the one of main and the new one,
// and returns what of the new one would break a program that worked with the old
// one. Nothing is returned when the tools' version went up: that says the break
// is meant.
func Compare(old, now []byte) ([]string, error) {
	var before, after toolFile
	if err := json.Unmarshal(old, &before); err != nil {
		return nil, fmt.Errorf("failed to read the old tools: %w", err)
	}
	if err := json.Unmarshal(now, &after); err != nil {
		return nil, fmt.Errorf("failed to read the new tools: %w", err)
	}
	switch {
	case after.Version < before.Version:
		return []string{fmt.Sprintf("the tools' version went down from %d to %d", before.Version, after.Version)}, nil
	case after.Version > before.Version:
		return nil, nil
	}
	tools := map[string]toolEntry{}
	for i := range after.Tools {
		tools[after.Tools[i].Name] = after.Tools[i]
	}
	var breaks []string
	for i := range before.Tools {
		was := &before.Tools[i]
		// Nobody can have used a tool that was never offered.
		if !was.Available {
			continue
		}
		is, ok := tools[was.Name]
		if !ok || !is.Available {
			breaks = append(breaks, "the tool "+was.Name+" is gone")
			continue
		}
		d := diff{tool: was.Name, parameters: true}
		d.walk("parameter", was.Parameters, is.Parameters)
		d.parameters = false
		d.walk("result", was.Result, is.Result)
		breaks = append(breaks, d.breaks...)
	}
	return breaks, nil
}

// diff compares the schemas of one tool.
type diff struct {
	tool       string
	parameters bool // a newly required field breaks a caller only here
	breaks     []string
}

func (d *diff) fail(path, what string) {
	d.breaks = append(d.breaks, d.tool+": "+path+" "+what)
}

func (d *diff) walk(path string, old, now any) {
	was, _ := old.(map[string]any)
	is, _ := now.(map[string]any)
	// additionalProperties can be true or false instead of a schema.
	if was == nil || is == nil {
		if fmt.Sprint(old) != fmt.Sprint(now) {
			d.fail(path, "has another type")
		}
		return
	}
	if a, b := typesOf(was), typesOf(is); a != b {
		d.fail(path, fmt.Sprintf("has another type: %s before, %s now", a, b))
		return
	}
	d.values(path, was["enum"], is["enum"])

	before, _ := was["properties"].(map[string]any)
	after, _ := is["properties"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(before)) {
		if _, ok := after[name]; !ok {
			d.fail(path+"."+name, "is gone")
			continue
		}
		d.walk(path+"."+name, before[name], after[name])
	}
	if d.parameters {
		required, _ := was["required"].([]any)
		needed, _ := is["required"].([]any)
		for _, name := range needed {
			if !slices.Contains(required, name) {
				d.fail(fmt.Sprintf("%s.%v", path, name), "is newly required")
			}
		}
	}
	for _, part := range []string{"items", "additionalProperties"} {
		if was[part] != nil || is[part] != nil {
			d.walk(path+"."+part, was[part], is[part])
		}
	}
}

// values reports a fixed value that a parameter no longer takes.
func (d *diff) values(path string, old, now any) {
	before, _ := old.([]any)
	after, fixed := now.([]any)
	if !d.parameters || !fixed {
		return
	}
	if before == nil {
		d.fail(path, "now takes fixed values only")
		return
	}
	for _, value := range before {
		if !slices.Contains(after, value) {
			d.fail(path, fmt.Sprintf("no longer takes %v", value))
		}
	}
}

// typesOf names the types of a schema in one order.
func typesOf(s map[string]any) string {
	switch t := s["type"].(type) {
	case string:
		return t
	case []any:
		names := make([]string, len(t))
		for i, name := range t {
			names[i] = fmt.Sprint(name)
		}
		slices.Sort(names)
		return strings.Join(names, " or ")
	}
	return "any"
}
