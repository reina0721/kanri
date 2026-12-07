// Package bind issues typed capability views during construction only.
package bind

import (
	"fmt"
	"reflect"
	"strings"
)

type Key[T any] struct {
	name  string
	major uint16
}

func NewKey[T any](name string, major uint16) Key[T] { return Key[T]{name, major} }

type Slot struct {
	Name  string
	Major uint16
	Type  reflect.Type
}

func (k Key[T]) Slot() Slot { return Slot{k.name, k.major, reflect.TypeFor[T]()} }

func (s Slot) String() string { return fmt.Sprintf("%s@%d (%v)", s.Name, s.Major, s.Type) }

func (s Slot) valid() bool { return strings.TrimSpace(s.Name) != "" && s.Major != 0 && s.Type != nil }

type cell[T any] struct{ value T }
type Writer struct{ view *view }
type Reader struct{ view *view }

func Provide[T any](w Writer, k Key[T], value T) error {
	if w.view == nil {
		return fmt.Errorf("bind: invalid writer for %s", k.Slot())
	}
	v := reflect.ValueOf(value)
	nilValue := !v.IsValid()
	if v.IsValid() {
		switch v.Kind() {
		case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice, reflect.UnsafePointer:
			nilValue = v.IsNil()
		}
	}
	if nilValue {
		return fmt.Errorf("bind: %s provided nil %s", w.view.owner, k.Slot())
	}
	_, err := w.view.access(k.Slot(), true, cell[T]{value})
	return err
}

func Require[T any](r Reader, k Key[T]) (T, error) {
	var zero T
	if r.view == nil {
		return zero, fmt.Errorf("bind: invalid reader for %s", k.Slot())
	}
	value, err := r.view.access(k.Slot(), false, nil)
	if err != nil {
		return zero, err
	}
	return value.(cell[T]).value, nil
}
