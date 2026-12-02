package cli

import "testing"

func TestOTLPRequested(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{}, false},
		{map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://lgtm:4318"}, true},
		{map[string]string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT": "http://lgtm:4318/v1/traces"}, true},
		{map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "http://lgtm:4318", "OTEL_SDK_DISABLED": "TRUE"}, false},
	}
	for _, c := range cases {
		if got := otlpRequested(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("env %v: got %v, want %v", c.env, got, c.want)
		}
	}
}
