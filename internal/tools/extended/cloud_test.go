package extended

import (
	"net/url"
	"testing"
)

func TestCloudQueryValuesAreEscaped(t *testing.T) {
	const base = "https://api.ui.com/v1/hosts"
	const token = "a+b/c==&pageSize=1#x"

	if got := pagedURL(base, "", ""); got != base {
		t.Errorf("no parameters: got %s", got)
	}
	u, err := url.Parse(pagedURL(base, "50", token))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("nextToken") != token || len(q["pageSize"]) != 1 || q.Get("pageSize") != "50" || u.Fragment != "" {
		t.Errorf("parameters changed in transit: %s", u)
	}

	u, err = url.Parse(withQuery(base, url.Values{"hostIds": {"a:1&b", "c"}}))
	if err != nil {
		t.Fatal(err)
	}
	if ids := u.Query()["hostIds"]; len(ids) != 2 || ids[0] != "a:1&b" || ids[1] != "c" {
		t.Errorf("host IDs changed in transit: %q", ids)
	}
}
