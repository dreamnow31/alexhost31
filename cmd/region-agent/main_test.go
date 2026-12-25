package main

import "testing"

func TestValidatePrivateListenAddress(t *testing.T) {
	accepted := []string{"127.0.0.1:56010", "10.10.0.5:56010", "[fd00::5]:56010"}
	for _, value := range accepted {
		if err := validatePrivateListenAddress(value); err != nil {
			t.Errorf("private address %q rejected: %v", value, err)
		}
	}
	rejected := []string{
		"",
		"0.0.0.0:56010",
		"::0:56010",
		"8.8.8.8:56010",
		"region.example.com:56010",
		"10.10.0.5:0",
		"10.10.0.5:70000",
		"10.10.0.5:service",
	}
	for _, value := range rejected {
		if err := validatePrivateListenAddress(value); err == nil {
			t.Errorf("unsafe address %q was accepted", value)
		}
	}
}
