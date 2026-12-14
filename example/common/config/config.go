// Package config loads settings into structs whose fields carry
// `env:"NAME"` tags.
package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"time"
)

type Provider interface {
	Get(key string) (string, bool)
}

func Env() Provider { return envProvider{} }

type envProvider struct{}

func (envProvider) Get(key string) (string, bool) { return os.LookupEnv(key) }

// Load fills the exported fields of the struct that target points to.
//
//   - A field tagged `env:"NAME"` gets the first non-empty value any provider
//     has for NAME. An empty value counts as unset; unset fields keep their
//     value, so the caller applies defaults and required checks afterwards.
//   - Supported field types: string (and named string types such as Secret),
//     bool, signed and unsigned integers, floats and time.Duration ("5s").
//     A tag on any other type is an error, never silently skipped.
//   - Untagged struct fields are loaded recursively.
//
// Errors name the key, never the value, so they are safe to log.
func Load(target any, providers ...Provider) error {
	v := reflect.ValueOf(target)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return errors.New("config: target must be a non-nil pointer to a struct")
	}
	return loadFields(v.Elem(), providers)
}

var durationType = reflect.TypeFor[time.Duration]()

func loadFields(v reflect.Value, providers []Provider) error {
	var problems []error
	t := v.Type()
	for i := range t.NumField() {
		field, value := t.Field(i), v.Field(i)
		if !field.IsExported() {
			continue
		}
		key, tagged := field.Tag.Lookup("env")
		if !tagged {
			if value.Kind() == reflect.Struct {
				if err := loadFields(value, providers); err != nil {
					problems = append(problems, err)
				}
			}
			continue
		}
		raw, ok := lookup(key, providers)
		if !ok {
			continue
		}
		if err := set(value, raw); err != nil {
			problems = append(problems, fmt.Errorf("config: %s: %w", key, err))
		}
	}
	return errors.Join(problems...)
}

func lookup(key string, providers []Provider) (string, bool) {
	for _, p := range providers {
		if raw, ok := p.Get(key); ok && raw != "" {
			return raw, true
		}
	}
	return "", false
}

// set never puts raw in its messages, because raw may be a secret; strconv
// errors would, so they are not wrapped.
func set(v reflect.Value, raw string) error {
	if v.Type() == durationType {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return errors.New("not a duration such as 500ms or 5s")
		}
		v.SetInt(int64(d))
		return nil
	}
	switch v.Kind() {
	case reflect.String:
		v.SetString(raw)
	case reflect.Bool:
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return errors.New("not a boolean")
		}
		v.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(raw, 10, v.Type().Bits())
		if err != nil {
			return fmt.Errorf("not an integer that fits %s", v.Type())
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(raw, 10, v.Type().Bits())
		if err != nil {
			return fmt.Errorf("not an unsigned integer that fits %s", v.Type())
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(raw, v.Type().Bits())
		if err != nil {
			return errors.New("not a number")
		}
		v.SetFloat(f)
	default:
		return fmt.Errorf("unsupported field type %s", v.Type())
	}
	return nil
}
