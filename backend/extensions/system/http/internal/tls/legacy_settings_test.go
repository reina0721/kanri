package tls

import "testing"

func TestHistoricalTransportInputs(t *testing.T) {
	s, err := Load(t.Context(), section{"SERVER_HOST": "127.0.0.1", "SERVER_PORT": ""})
	if err != nil || s.Address != "127.0.0.1:30000" {
		t.Fatal(s, err)
	}
	for _, v := range []section{{"SERVER_PORT": "65536"}, {"SSL_KEY": "bad"}, {"SERVER_ENV": "prod"}} {
		if _, err := Load(t.Context(), v); err == nil {
			t.Fatal("accepted invalid HTTP settings")
		}
	}
}
