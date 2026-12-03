package server

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// schemaFor generates a JSON schema for In and enriches it with constraints
// declared via struct tags (`enum`, `minimum`, `maximum`) that jsonschema.For
// does not parse natively.
func schemaFor[In any]() (*jsonschema.Schema, error) {
	s, err := jsonschema.For[In](nil)
	if err != nil {
		return nil, err
	}
	if err := applyStructTagConstraints(s, s, reflect.TypeFor[In]()); err != nil {
		return nil, err
	}
	return s, nil
}

func applyStructTagConstraints(root, cur *jsonschema.Schema, t reflect.Type) error {
	if cur == nil {
		return nil
	}
	if cur.Ref != "" {
		cur = resolveSchemaRef(root, cur.Ref)
		if cur == nil {
			return nil
		}
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}

	for i := range t.NumField() {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		jsonName, skip := jsonFieldName(f)
		if skip {
			continue
		}
		if jsonName == "" && f.Anonymous {
			if err := applyStructTagConstraints(root, cur, f.Type); err != nil {
				return err
			}
			continue
		}
		if cur.Properties == nil {
			continue
		}
		prop, ok := cur.Properties[jsonName]
		if !ok || prop == nil {
			continue
		}
		target := prop
		if target.Ref != "" {
			if resolved := resolveSchemaRef(root, target.Ref); resolved != nil {
				target = resolved
			}
		}

		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}

		if enumTag := f.Tag.Get("enum"); enumTag != "" {
			vals := parseEnumTag(enumTag)
			if ft.Kind() == reflect.Slice || ft.Kind() == reflect.Array {
				if target.Items != nil {
					target.Items.Enum = vals
				}
			} else {
				target.Enum = vals
			}
		}

		if minTag := f.Tag.Get("minimum"); minTag != "" {
			v, err := strconv.ParseFloat(minTag, 64)
			if err != nil {
				return fmt.Errorf("invalid minimum tag %q on field %s.%s: %w", minTag, t.Name(), f.Name, err)
			}
			target.Minimum = &v
		}

		if maxTag := f.Tag.Get("maximum"); maxTag != "" {
			v, err := strconv.ParseFloat(maxTag, 64)
			if err != nil {
				return fmt.Errorf("invalid maximum tag %q on field %s.%s: %w", maxTag, t.Name(), f.Name, err)
			}
			target.Maximum = &v
		}

		switch ft.Kind() {
		case reflect.Struct:
			if err := applyStructTagConstraints(root, target, ft); err != nil {
				return err
			}
		case reflect.Slice, reflect.Array:
			elem := ft.Elem()
			for elem.Kind() == reflect.Pointer {
				elem = elem.Elem()
			}
			if elem.Kind() == reflect.Struct && target.Items != nil {
				if err := applyStructTagConstraints(root, target.Items, elem); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func resolveSchemaRef(root *jsonschema.Schema, ref string) *jsonschema.Schema {
	const prefix = "#/$defs/"
	if root == nil || !strings.HasPrefix(ref, prefix) {
		return nil
	}
	return root.Defs[strings.TrimPrefix(ref, prefix)]
}

func jsonFieldName(f reflect.StructField) (name string, skip bool) {
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", true
	}
	if tag != "" {
		head, _, _ := strings.Cut(tag, ",")
		if head != "" {
			return head, false
		}
	}
	if f.Anonymous {
		return "", false
	}
	return f.Name, false
}

func parseEnumTag(tag string) []any {
	parts := strings.Split(tag, ",")
	vals := make([]any, 0, len(parts))
	for _, part := range parts {
		if v := strings.TrimSpace(part); v != "" {
			vals = append(vals, v)
		}
	}
	return vals
}

var toolTitleAcronyms = map[string]string{
	"ontap":      "ONTAP",
	"svm":        "SVM",
	"nfs":        "NFS",
	"cifs":       "CIFS",
	"dns":        "DNS",
	"qos":        "QoS",
	"lun":        "LUN",
	"nvme":       "NVMe",
	"iscsi":      "iSCSI",
	"fcp":        "FCP",
	"fc":         "FC",
	"ip":         "IP",
	"igroup":     "IGroup",
	"snapmirror": "SnapMirror",
	"get":        "GET",
}

var toolTitleLowerWords = map[string]bool{
	"in": true,
	"of": true,
}

// toolTitle converts a snake_case MCP tool name into a human-friendly title.
func toolTitle(name string) string {
	parts := strings.Split(name, "_")
	words := make([]string, 0, len(parts))
	for i, part := range parts {
		if part == "" {
			continue
		}
		lower := strings.ToLower(part)
		if mapped, ok := toolTitleAcronyms[lower]; ok {
			words = append(words, mapped)
			continue
		}
		if i > 0 && toolTitleLowerWords[lower] {
			words = append(words, lower)
			continue
		}
		words = append(words, strings.ToUpper(lower[:1])+lower[1:])
	}
	return strings.Join(words, " ")
}
