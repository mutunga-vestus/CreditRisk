package handlers

import "testing"

func TestTemplatesParse(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("a template failed to parse: %v", r)
		}
	}()
	New(Deps{})
}
