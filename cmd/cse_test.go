package cmd

import "testing"

func TestCronQuote(t *testing.T) {
	got := cronQuote("/home/John Doe/it's 100%/ssk")
	want := `'/home/John Doe/it'\''s 100\%/ssk'`
	if got != want {
		t.Fatalf("cronQuote = %s, want %s", got, want)
	}
}
