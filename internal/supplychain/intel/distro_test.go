package intel

import (
	"slices"
	"testing"
)

func TestParseDistro(t *testing.T) {
	deb := `{"id":"DEBIAN-CVE-2024-1","upstream":["CVE-2024-1"],"affected":[
		{"package":{"ecosystem":"Debian:12","name":"openssl"},"ecosystem_specific":{"urgency":"medium"},
		 "ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"3.0.11-1~deb12u2"}]}],"versions":["3.0.9-1","3.0.11-1~deb12u1"]},
		{"package":{"ecosystem":"Debian:11","name":"openssl"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]},
		{"package":{"ecosystem":"Alpine:v3.20","name":"openssl"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]}]}`
	a, err := ParseOSV("Debian", []byte(deb))
	if err != nil || a == nil {
		t.Fatal(a, err)
	}
	if len(a.Affected) != 2 || a.Affected[0].Package != "12/openssl" || a.Affected[1].Package != "11/openssl" || a.Affected[0].Versions != nil {
		t.Fatalf("affected: %+v", a.Affected)
	}
	if a.Severity != "MEDIUM" || !slices.Contains(a.Aliases, "CVE-2024-1") {
		t.Fatalf("severity %s, aliases %v", a.Severity, a.Aliases)
	}
	if !Affects("Debian", "3.0.11-1~deb12u1", a.Affected[0]) || Affects("Debian", "3.0.11-1~deb12u2", a.Affected[0]) || !Affects("Debian", "3.0.2-1", a.Affected[0]) {
		t.Fatal("dpkg order")
	}
	if a, _ := ParseOSV("Debian", []byte(`{"id":"DSA-1-1","affected":[{"package":{"ecosystem":"Debian:12","name":"x"},"versions":["1"]}]}`)); a != nil {
		t.Fatal("DSA records repeat DEBIAN- ones")
	}

	alma := `{"id":"ALSA-2024:1","summary":"Important: openssl security update","affected":[
		{"package":{"ecosystem":"AlmaLinux:9","name":"openssl-libs"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1:3.0.7-27.el9"}]}]},
		{"package":{"ecosystem":"AlmaLinux:9","name":"nodejs"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1:18.1-1.module+el9.1+1"}]}]}]}`
	a, _ = ParseOSV("AlmaLinux", []byte(alma))
	if a == nil || len(a.Affected) != 1 || a.Affected[0].Package != "9/openssl-libs" || a.Severity != "HIGH" {
		t.Fatalf("alma: %+v", a)
	}
	if !Affects("AlmaLinux", "1:3.0.7-26.el9", a.Affected[0]) || Affects("AlmaLinux", "1:3.0.7-27.el9_1", a.Affected[0]) {
		t.Fatal("rpm order")
	}
	if a, _ := ParseOSV("AlmaLinux", []byte(`{"id":"ALBA-2024:1","affected":[{"package":{"ecosystem":"AlmaLinux:9","name":"x"},"versions":["1"]}]}`)); a != nil {
		t.Fatal("bug fix errata are not advisories")
	}

	alp := `{"id":"ALPINE-CVE-2024-2","affected":[{"package":{"ecosystem":"Alpine:v3.20","name":"busybox"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1.36.1-r29"}]}]}]}`
	a, _ = ParseOSV("Alpine", []byte(alp))
	if a == nil || a.Affected[0].Package != "v3.20/busybox" || !Affects("Alpine", "1.36.1-r28", a.Affected[0]) || Affects("Alpine", "1.36.1-r29", a.Affected[0]) {
		t.Fatalf("alpine: %+v", a)
	}
}

// TestParseUbuntuRedHat: Ubuntu's priority is the severity without CVSS;
// Red Hat channels share a release and their repeated entries collapse
// (spec 046).
func TestParseUbuntuRedHat(t *testing.T) {
	ub := `{"id":"UBUNTU-CVE-2024-2","severity":[{"type":"Ubuntu","score":"high"},{"type":"CVSS_V4","score":"CVSS:4.0/AV:N"}],"affected":[
		{"package":{"ecosystem":"Ubuntu:24.04:LTS","name":"openssl"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"3.0.13-0ubuntu3.4"}]}],"versions":["3.0.13-0ubuntu3"]},
		{"package":{"ecosystem":"Ubuntu:Pro:20.04:LTS","name":"openssl"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]}]}`
	a, err := ParseOSV("Ubuntu", []byte(ub))
	if err != nil || a == nil || a.Severity != "HIGH" || len(a.Affected) != 2 || a.Affected[0].Package != "24.04:LTS/openssl" ||
		a.Affected[1].Package != "Pro:20.04:LTS/openssl" || a.Affected[0].Versions != nil {
		t.Fatalf("ubuntu: %+v %v", a, err)
	}
	if !Affects("Ubuntu", "3.0.13-0ubuntu3.1", a.Affected[0]) || Affects("Ubuntu", "3.0.13-0ubuntu3.4", a.Affected[0]) {
		t.Fatal("ubuntu order")
	}
	for _, id := range []string{"USN-7000-1", "LSN-0100-1"} { // notices repeat the CVE records
		if a, _ := ParseOSV("Ubuntu", []byte(`{"id":"`+id+`","affected":[{"package":{"ecosystem":"Ubuntu:24.04:LTS","name":"x"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]}]}`)); a != nil {
			t.Fatalf("%s loaded", id)
		}
	}
	rh := `{"id":"RHSA-2024:1","summary":"Red Hat Security Advisory: openssl security update","affected":[
		{"package":{"ecosystem":"Red Hat:enterprise_linux:9::baseos","name":"openssl-libs"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1:3.0.7-27.el9"}]}]},
		{"package":{"ecosystem":"Red Hat:enterprise_linux:9::appstream","name":"openssl-libs"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1:3.0.7-27.el9"}]}]},
		{"package":{"ecosystem":"Red Hat:rhel_eus:9.4::baseos","name":"openssl-libs"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1:3.0.7-25.el9_4.1"}]}]},
		{"package":{"ecosystem":"Red Hat:enterprise_linux:8::appstream","name":"nodejs"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"},{"fixed":"1:20.11.1-1.module+el8.9.0+21380+12032667"}]}]}]}`
	a, err = ParseOSV("Red Hat", []byte(rh))
	if err != nil || a == nil || len(a.Affected) != 2 || a.Affected[0].Package != "enterprise_linux:9/openssl-libs" || a.Affected[1].Package != "rhel_eus:9.4/openssl-libs" {
		t.Fatalf("red hat: %+v %v", a, err)
	}
	if !Affects("Red Hat", "1:3.0.7-24.el9", a.Affected[0]) || Affects("Red Hat", "1:3.0.7-27.el9", a.Affected[0]) {
		t.Fatal("rpm order")
	}
	if a, _ := ParseOSV("Red Hat", []byte(`{"id":"RHBA-2024:2","affected":[{"package":{"ecosystem":"Red Hat:enterprise_linux:9::baseos","name":"x"},"ranges":[{"type":"ECOSYSTEM","events":[{"introduced":"0"}]}]}]}`)); a != nil {
		t.Fatal("bug fix errata loaded")
	}
	for rel, ok := range map[string]bool{"24.04:LTS": true, "Pro:FIPS-updates:22.04:LTS": true, "25.10": true, "24.04": false, "Pro:20.04": false, "noble": false, "24.04/x": false} {
		if ValidRelease("Ubuntu", rel) != ok {
			t.Errorf("ubuntu release %q", rel)
		}
	}
	for rel, ok := range map[string]bool{"enterprise_linux:9": true, "rhel_eus:9.4": true, "enterprise_linux:10.2": true, "9": false, "enterprise_linux:9::baseos": false} {
		if ValidRelease("Red Hat", rel) != ok {
			t.Errorf("red hat release %q", rel)
		}
	}
}
