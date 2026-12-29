package history

import "testing"

func TestParseQueryRef(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantID     string
		wantServer string
		wantError  bool
	}{
		{name: "canonical", input: "SG_szsc-scheduled__gateway__9e6ed79d_c36b_4218_ab3e_400924d4e570", wantID: "SG_szsc-scheduled__gateway__9e6ed79d_c36b_4218_ab3e_400924d4e570"},
		{name: "bare id in query link", input: "https://history.example/ui/query.html?query-id-example", wantID: "query-id-example", wantServer: "https://history.example"},
		{name: "named query id", input: "https://history.example/presto/ui/query.html?queryId=abc-123", wantID: "abc-123", wantServer: "https://history.example/presto"},
		{name: "invalid url path", input: "https://history.example/ui/", wantError: true},
		{name: "invalid id", input: "bad/id", wantError: true},
		{name: "missing link id", input: "https://history.example/ui/query.html", wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := ParseQueryRef(test.input)
			if test.wantError {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.ID != test.wantID || got.ServerURL != test.wantServer {
				t.Fatalf("got %#v, want ID=%q server=%q", got, test.wantID, test.wantServer)
			}
		})
	}
}
