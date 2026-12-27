package recipe

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
)

// IDFromSource is the file name stem of a recipe source.
func IDFromSource(source string) string {
	base := filepath.Base(strings.TrimPrefix(source, "builtin:"))
	base = strings.TrimSuffix(base, ".recipe.yaml")
	base = strings.TrimSuffix(base, ".recipe.yml")
	return strings.TrimSuffix(strings.TrimSuffix(base, ".yaml"), ".yml")
}

// Parse decodes one recipe file. It checks YAML syntax and the schema
// (field names and types), not cross-file rules (see Resolve and Validate).
func Parse(source string, b []byte) (*Recipe, error) {
	v, err := parseYAML(b)
	if err != nil {
		return nil, err
	}
	doc, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("a recipe must be a YAML map")
	}
	r, err := decode(doc)
	if err != nil {
		return nil, err
	}
	r.ID = IDFromSource(source)
	r.Source = source
	r.Fragment = strings.HasPrefix(r.ID, "_")
	r.doc = doc
	normalizeV2(r)
	return r, nil
}

// decode turns a document into a Recipe through JSON: unknown fields and
// wrong types are errors. Numbers in env and args become json.Number.
func decode(doc map[string]any) (*Recipe, error) {
	_, hasID := doc["id"]
	engMap, hasEngMap := doc["engine"].(map[string]any)
	if hasID || hasEngMap {
		cp := make(map[string]any, len(doc)+1)
		for k, v := range doc {
			cp[k] = v
		}
		if hasID {
			delete(cp, "id")
		}
		if hasEngMap {
			delete(cp, "engine")
			cp["engine_pin"] = engMap
		}
		doc = cp
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	dec.UseNumber()
	var sp Spec
	if err := dec.Decode(&sp); err != nil {
		return nil, schemaError(err)
	}
	return &Recipe{Spec: sp}, nil
}

func schemaError(err error) error {
	if e, ok := err.(*json.UnmarshalTypeError); ok {
		return fmt.Errorf("%s: want %s, got %s", e.Field, e.Type, e.Value)
	}
	return fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "json: "))
}

// docOf returns the schema document of r (no id/source; extends removed).
func docOf(r *Recipe) map[string]any {
	sp := r.Spec
	sp.Extends = nil
	b, _ := json.Marshal(sp)
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var m map[string]any
	_ = dec.Decode(&m)
	return m
}

// Resolve merges the extends chain of id (spec §7.3): parents depth first,
// left to right, then the file itself. A cycle or a missing parent is an
// error. The result keeps the file's own id, source and extends list.
func (s Set) Resolve(id string) (*Recipe, error) {
	r, ok := s.Recipes[id]
	if !ok {
		return nil, fmt.Errorf("unknown recipe %q", id)
	}
	var layers []*Recipe
	doc, err := s.resolveDoc(id, nil, &layers, r.Schema == 2)
	if err != nil {
		return nil, err
	}
	delete(doc, "extends")
	delete(doc, "why")
	if why := mergeWhy(layers); len(why) > 0 {
		doc["why"] = why
	}
	out, err := decode(doc)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", id, err)
	}
	out.ID, out.Source, out.Fragment = r.ID, r.Source, r.Fragment
	out.Extends = r.Extends
	out.doc = r.doc
	normalizeV2(out)
	return out, nil
}

func (s Set) resolveDoc(id string, stack []string, layers *[]*Recipe, v2 bool) (map[string]any, error) {
	for _, x := range stack {
		if x == id {
			return nil, fmt.Errorf("extends cycle: %s -> %s", strings.Join(stack, " -> "), id)
		}
	}
	r, ok := s.Recipes[id]
	if !ok && v2 && strings.Contains(id, "/") {
		base := filepath.Base(id)
		r, ok = s.Recipes[base]
		if ok {
			for _, x := range stack {
				if x == base {
					return nil, fmt.Errorf("extends cycle: %s -> %s", strings.Join(stack, " -> "), base)
				}
			}
			id = base
		}
	}
	if !ok {
		if len(stack) > 0 {
			return nil, fmt.Errorf("%s extends unknown recipe %q", stack[len(stack)-1], id)
		}
		return nil, fmt.Errorf("unknown recipe %q", id)
	}
	stack = append(stack, id)
	acc := map[string]any{}
	for _, parent := range r.Extends {
		pd, err := s.resolveDoc(parent, stack, layers, v2)
		if err != nil {
			return nil, err
		}
		merge(acc, pd, "")
	}
	*layers = append(*layers, r)
	own := deepCopy(r.doc).(map[string]any)
	delete(own, "extends")
	merge(acc, own, "")
	return acc, nil
}

// mergeWhy merges reason maps in layer order. A later reason replaces an
// earlier reason for the same key. A null reason removes it.
func mergeWhy(layers []*Recipe) map[string]any {
	out := map[string]any{}
	for _, r := range layers {
		why, ok := r.doc["why"].(map[string]any)
		if !ok {
			continue
		}
		for key, reason := range why {
			if reason == nil {
				delete(out, key)
				continue
			}
			out[key] = deepCopy(reason)
		}
	}
	return out
}
