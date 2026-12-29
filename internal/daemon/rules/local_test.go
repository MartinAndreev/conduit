package rules

import "testing"

func TestDecideLocalDaemon(t *testing.T) {
	for name, tc := range map[string]struct {
		facts LocalDaemonFacts
		want  LocalDaemonKind
	}{
		"nothing runs":              {LocalDaemonFacts{AppVersion: "0.9.1"}, LocalDaemonStart},
		"data in use, no answer":    {LocalDaemonFacts{DataInUse: true, AppVersion: "0.9.1"}, LocalDaemonWait},
		"same version":              {LocalDaemonFacts{Answers: true, DaemonVersion: "0.9.1", AppVersion: "0.9.1"}, LocalDaemonUse},
		"older daemon":              {LocalDaemonFacts{Answers: true, DaemonVersion: "0.9.0", AppVersion: "0.9.1"}, LocalDaemonReplace},
		"newer daemon":              {LocalDaemonFacts{Answers: true, DaemonVersion: "0.10.0", AppVersion: "0.9.1"}, LocalDaemonNewer},
		"daemon without a version":  {LocalDaemonFacts{Answers: true, AppVersion: "0.9.1"}, LocalDaemonReplace},
		"app over a source build":   {LocalDaemonFacts{Answers: true, DaemonVersion: "0.0.0-dev", DaemonIsDevelopment: true, AppVersion: "0.9.1"}, LocalDaemonReplace},
		"source build over release": {LocalDaemonFacts{Answers: true, DaemonVersion: "0.9.1", AppVersion: "0.0.0-dev+1", AppIsDevelopment: true}, LocalDaemonReplace},
		"two source builds":         {LocalDaemonFacts{Answers: true, DaemonVersion: "0.0.0-dev+1", DaemonIsDevelopment: true, AppVersion: "0.0.0-dev+2", AppIsDevelopment: true}, LocalDaemonUse},
	} {
		if got := DecideLocalDaemon(tc.facts); got.Kind != tc.want || got.Reason == "" {
			t.Errorf("%s: %+v, want %s", name, got, tc.want)
		}
	}
}
