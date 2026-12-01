package javaparse

import (
	"testing"

	"golang-anything/internal/model"
)

func TestReceiver(t *testing.T) {
	class, name := Receiver(model.Func{Name: "slugify", Receiver: "com.acme.Strings"})
	if class != "com.acme.Strings" || name != "slugify" {
		t.Fatalf("receiver = %q %q", class, name)
	}
	class, name = Receiver(model.Func{Name: "com.acme.Strings.slugify"})
	if class != "com.acme.Strings" || name != "slugify" {
		t.Fatalf("dotted receiver = %q %q", class, name)
	}
	class, name = Receiver(model.Func{Name: "slugify"})
	if class != "" || name != "slugify" {
		t.Fatalf("plain receiver = %q %q", class, name)
	}
}
