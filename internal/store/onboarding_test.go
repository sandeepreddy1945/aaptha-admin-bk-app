package store

import (
	"reflect"
	"testing"
)

func TestDecodeAllowedMIMETypes(t *testing.T) {
	got, err := decodeAllowedMIMETypes(`["application/pdf","image/png"]`)
	if err != nil {
		t.Fatalf("decodeAllowedMIMETypes() error = %v", err)
	}
	want := []string{"application/pdf", "image/png"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("decodeAllowedMIMETypes() = %#v, want %#v", got, want)
	}

	empty, err := decodeAllowedMIMETypes(`[]`)
	if err != nil {
		t.Fatalf("decode empty MIME type array: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty MIME type array = %#v, want non-nil empty slice", empty)
	}

	if _, err := decodeAllowedMIMETypes(`not-json`); err == nil {
		t.Fatal("decodeAllowedMIMETypes() accepted malformed JSON")
	}
}
