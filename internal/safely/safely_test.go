package safely

import (
	"errors"
	"strings"
	"testing"
)

func TestDo(t *testing.T) {
	want := errors.New("failed")
	if err := Do("work", func() error { return want }); !errors.Is(err, want) {
		t.Errorf("error = %v, want %v", err, want)
	}
	if err := Do("work", func() error { return nil }); err != nil {
		t.Errorf("error = %v, want nil", err)
	}
}

func TestDo_PanicBecomesError(t *testing.T) {
	err := Do("work", func() error { panic("broken") })
	if err == nil || !strings.Contains(err.Error(), "work: panic: broken") {
		t.Errorf("error = %v, want the panic", err)
	}
}
