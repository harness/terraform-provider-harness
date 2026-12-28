package pipeline

import "testing"

func TestPipelineListID(t *testing.T) {
	tests := []struct {
		name      string
		accountID string
		org       string
		project   string
		want      string
	}{
		{name: "account", accountID: "acc", want: "account/acc"},
		{name: "org", accountID: "acc", org: "same", want: "org/same"},
		{name: "project compatibility", accountID: "acc", org: "org", project: "same", want: "same"},
		{name: "literal account org", accountID: "acc", org: "account", want: "org/account"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pipelineListID(tt.accountID, tt.org, tt.project); got != tt.want {
				t.Fatalf("pipelineListID() = %q, want %q", got, tt.want)
			}
		})
	}
}
