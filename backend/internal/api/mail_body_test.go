package api

import (
	"strings"
	"testing"
)

func TestComposedPastedPicturesBecomeInline(t *testing.T) {
	c := composedMail{Text: "see", HTML: `<p>see</p><img src="data:image/png;base64,UE5H">`, Files: []composedFile{{Name: "a.txt", Mimetype: "text/plain", Data: "aGk="}}}
	b, err := c.body()
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Inline) != 1 || string(b.Inline[0].Data) != "PNG" || !strings.Contains(b.HTML, `src="cid:`+b.Inline[0].ContentID+`"`) || strings.Contains(b.HTML, "data:") {
		t.Fatalf("%+v", b)
	}
	if len(b.Files) != 1 || string(b.Files[0].Data) != "hi" {
		t.Fatalf("files %+v", b.Files)
	}
	if _, err := (composedMail{Text: "x", HTML: `<img src="data:image/png;base64,!!!">`}).body(); err != nil {
		t.Fatal("regex should not match invalid chars; left as is")
	}
}
