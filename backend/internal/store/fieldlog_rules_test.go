package store

import (
	"context"
	"testing"
)

func TestMaskPersonalHidesContactAndIDNumbers(t *testing.T) {
	cases := map[string]string{
		"Call Lakshmi on +91 98400 11204 today":    "Call Lakshmi on [phone] today",
		"mail ravi.kumar@plant.example now":        "mail [email] now",
		"Aadhaar 1234 5678 9012 check":             "Aadhaar [id number] check",
		"PAN ABCDE1234F":                           "PAN [PAN]",
		"card 4111 1111 1111 1111 declined":        "card [card] declined",
		"P-3 bearing 78 degree, WO-0972, 6205-2RS": "P-3 bearing 78 degree, WO-0972, 6205-2RS",
		"error rate 1.6% for 10 minutes":           "error rate 1.6% for 10 minutes",
	}
	for in, want := range cases {
		if got := MaskPersonal(in); got != want {
			t.Errorf("MaskPersonal(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUploadsTipsAndActionsStayWithTheirOrganisationType(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	if err := s.SetVoicePack(ctx, PackSoftware); err != nil {
		t.Fatal(err)
	}
	up, err := s.AddDoc(ctx, FieldDoc{Org: "eng", Kind: "sop", Title: "Hotfix checklist", Lang: "en", Authority: 2, Source: "Uploaded", Body: "incident id and approval"}, "hotfix", "")
	if err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		docs, _ := s.AllDocs(ctx)
		for _, d := range docs {
			if d.ID == up.ID {
				return true
			}
		}
		return false
	}
	if !has() {
		t.Fatal("the upload is missing in its own organisation")
	}
	if err := s.SetVoicePack(ctx, PackFactory); err != nil {
		t.Fatal(err)
	}
	if has() {
		t.Fatal("a software upload shows up in the factory")
	}
	if src, _ := s.FieldDocs(ctx); len(src) == 0 {
		t.Fatal("the factory lost its own documents")
	}
	if err := s.SetVoicePack(ctx, PackSoftware); err != nil {
		t.Fatal(err)
	}
	if !has() {
		t.Fatal("the upload did not come back with its organisation")
	}
}
