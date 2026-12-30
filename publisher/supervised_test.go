// SPDX-License-Identifier: MIT
// Copyright (C) 2026 The go-hamqtt Authors.

package publisher

import "testing"

func fakeProbes(env map[string]string, files ...string) supervisorProbes {
	return supervisorProbes{
		getenv: func(k string) string { return env[k] },
		exists: func(path string) bool {
			for _, f := range files {
				if f == path {
					return true
				}
			}
			return false
		},
	}
}

// TestDetectSupervised: the rules of openccu-loom's detectSupervisedRestart,
// plus the explicit false that lets an operator overrule a false positive,
// and without its systemd rule: a unit restarts a process after a clean exit
// only with Restart=always, which nothing the process reads tells.
func TestDetectSupervised(t *testing.T) {
	t.Parallel()

	const v = "MTEC_SUPERVISED"
	cases := []struct {
		name   string
		envVar string
		probes supervisorProbes
		want   bool
	}{
		{"bare shell", v, fakeProbes(nil), false},
		{"explicit 1", v, fakeProbes(map[string]string{v: "1"}), true},
		{"explicit TRUE", v, fakeProbes(map[string]string{v: " TRUE "}), true},
		{"explicit 0 beats docker", v, fakeProbes(map[string]string{v: "0"}, "/.dockerenv"), false},
		{"explicit false beats kubernetes", v, fakeProbes(map[string]string{v: "false", "KUBERNETES_SERVICE_HOST": "10.0.0.1"}), false},
		{"unparseable falls through", v, fakeProbes(map[string]string{v: "maybe"}, "/.dockerenv"), true},
		{"no variable named", "", fakeProbes(map[string]string{"": "0"}, "/.dockerenv"), true},
		{"systemd journal", v, fakeProbes(map[string]string{"JOURNAL_STREAM": "8:1"}), false},
		{"systemd runtime dir", v, fakeProbes(nil, "/run/systemd/system"), false},
		{"systemd with explicit 1", v, fakeProbes(map[string]string{v: "1", "JOURNAL_STREAM": "8:1"}, "/run/systemd/system"), true},
		{"invocation id alone", v, fakeProbes(map[string]string{"INVOCATION_ID": "abc"}), false},
		{"kubernetes", v, fakeProbes(map[string]string{"KUBERNETES_SERVICE_HOST": "10.0.0.1"}), true},
		{"docker", v, fakeProbes(nil, "/.dockerenv"), true},
	}
	for _, c := range cases {
		if got := detectSupervised(c.envVar, c.probes); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

// TestDetectSupervisedIsAnInstanceAnswer: the exported form plugs into
// InstanceConfig.Supervised and answers the same every time.
func TestDetectSupervisedIsAnInstanceAnswer(t *testing.T) {
	t.Parallel()

	answer := DetectSupervised("GO_HAMQTT_TEST_UNSET_SUPERVISED")
	cfg := InstanceConfig{Supervised: answer}
	if cfg.Supervised() != answer() {
		t.Error("the answer changed between calls")
	}
}
