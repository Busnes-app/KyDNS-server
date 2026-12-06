package registry

import (
	"errors"
	"strings"
	"testing"
)

func TestValidateLabel(t *testing.T) {
	t.Parallel()
	valid := []string{"a", "kypost", "web-mail", "n1", strings.Repeat("x", 63)}
	invalid := []string{"", "-lead", "trail-", "under_score", "has.dot", strings.Repeat("x", 64), "UPPER!"}
	for _, s := range valid {
		if err := ValidateLabel(s); err != nil {
			t.Errorf("ValidateLabel(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range invalid {
		if err := ValidateLabel(s); err == nil {
			t.Errorf("ValidateLabel(%q) = nil, want error", s)
		}
	}
}

func TestValidateNameRequiresPrivateDomain(t *testing.T) {
	t.Parallel()
	const zone = "home.arpa."
	if err := ValidateName("kypost.home.arpa.", zone); err != nil {
		t.Errorf("in-zone name rejected: %v", err)
	}
	if err := ValidateName("kypost.example.com.", zone); err == nil {
		t.Error("out-of-zone name accepted, want error")
	}
	if err := ValidateName("home.arpa.", zone); err == nil {
		t.Error("bare apex accepted, want error")
	}
	if err := ValidateName("*.home.arpa.", zone); err == nil {
		t.Error("wildcard accepted, want error")
	}
}

// RFC 1035 caps a name at 255 wire octets: 253 characters without the
// trailing dot, 254 with it.
func TestValidateNameLengthBoundary(t *testing.T) {
	t.Parallel()
	labels := strings.Repeat(strings.Repeat("a", 63)+".", 3)
	ok := labels + strings.Repeat("d", 51) + ".home.arpa." // 254 with the dot
	if len(ok) != 254 {
		t.Fatalf("fixture length %d, want 254", len(ok))
	}
	if err := ValidateName(ok, "home.arpa."); err != nil {
		t.Errorf("253-character name rejected: %v", err)
	}
	if err := ValidateName(labels+strings.Repeat("d", 52)+".home.arpa.", "home.arpa."); err == nil {
		t.Error("254-character name accepted, want error")
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"KyPost.Home.Arpa":  "kypost.home.arpa.",
		"kypost.home.arpa.": "kypost.home.arpa.",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateAddress(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"192.168.1.20", "100.101.102.103", "fd00::1"} {
		if err := ValidateAddress(s); err != nil {
			t.Errorf("ValidateAddress(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range []string{"", "192.168.1", "not-an-ip", "192.168.1.20/24"} {
		if err := ValidateAddress(s); err == nil {
			t.Errorf("ValidateAddress(%q) = nil, want error", s)
		}
	}
}

func TestValidateRecordType(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"A", "AAAA", "CNAME", "PTR"} {
		if err := ValidateRecordType(s); err != nil {
			t.Errorf("ValidateRecordType(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range []string{"TXT", "MX", "SRV", "", "a"} {
		if err := ValidateRecordType(s); err == nil {
			t.Errorf("ValidateRecordType(%q) = nil, want error", s)
		}
	}
}

// The error must name the offending field so the CLI and the UI render the
// same failure.
func TestValidationErrorCarriesField(t *testing.T) {
	t.Parallel()
	err := ValidateAddress("nope")
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error %v is not a *ValidationError", err)
	}
	if ve.Field != "address" || ve.Code == "" {
		t.Errorf("Field = %q, Code = %q, want both populated", ve.Field, ve.Code)
	}
}

func TestValidateMAC(t *testing.T) {
	t.Parallel()
	good := []string{
		"aa:bb:cc:dd:ee:ff",
		"AA:BB:CC:DD:EE:FF",
		"aa-bb-cc-dd-ee-ff",
		"", // a service without a reservation is the normal case
	}
	for _, s := range good {
		if err := ValidateMAC(s); err != nil {
			t.Errorf("ValidateMAC(%q) = %v, want nil", s, err)
		}
	}
	bad := []string{
		"nonsense",
		"aa:bb:cc:dd:ee",
		"aa:bb:cc:dd:ee:ff:00:11", // an EUI-64, not an Ethernet MAC
		"zz:bb:cc:dd:ee:ff",
	}
	for _, s := range bad {
		if err := ValidateMAC(s); err == nil {
			t.Errorf("ValidateMAC(%q) = nil, want an error", s)
		}
	}
}

// TestNormalizeMAC is deliberately the same table as dhcpd's TestNormalizeMAC.
// The two normalizers are separate functions - registry must not import dhcpd
// for one string helper - so these two tables are the only thing that will say
// so if they ever diverge. A reservation and a lease compare as plain strings,
// so divergence would silently stop matching them.
func TestNormalizeMAC(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"AA:BB:CC:DD:EE:FF", "aa:bb:cc:dd:ee:ff"},
		{"aa-bb-cc-dd-ee-ff", "aa:bb:cc:dd:ee:ff"},
		{"aabb.ccdd.eeff", "aa:bb:cc:dd:ee:ff"},
		{"AABBCCDDEEFF", "aa:bb:cc:dd:ee:ff"}, // no separators; the comment claims this
		{"  aa:bb:cc:dd:ee:ff  ", "aa:bb:cc:dd:ee:ff"},
		{"a:b:c:d:e:f", "a:b:c:d:e:f"}, // does not parse; falls back lowercased
		{"not-a-mac", "not-a-mac"},
		{"", ""},
	}
	for _, c := range cases {
		if got := NormalizeMAC(c.in); got != c.want {
			t.Errorf("NormalizeMAC(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
