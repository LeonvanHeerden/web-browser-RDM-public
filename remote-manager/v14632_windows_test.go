package main

import (
	"strings"
	"testing"
)

func TestV14632NetboxAddress(t *testing.T) {
	for _, ok := range []string{"netbox.example.com", "https://netbox.example.com/", "HTTP://NetBox.example.com:8000/netbox/api/", "https://[2001:db8::1]:8443", "https://čvor.example.com",
		"https://netbox.example.com:", "https://a_b~c.example.com/x y?q=1#top", "https://हिन्दी.example.com"} {
		if u, err := netboxBase(ok); err != nil || u.Host == "" || strings.HasSuffix(u.String(), "/") {
			t.Errorf("%s: %v %v", ok, u, err)
		}
	}
	for bad, why := range map[string]string{"https://user:pw@netbox.example.com": "credentials", "ftp://netbox.example.com": "", "https://": "", "https://net box": "", "https://a\\@b": "", "https://a\nb": "", "https://netbox.example.com/\x00": ""} {
		if u, err := netboxBase(bad); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%q: %v %v", bad, u, err)
		}
	}
}
