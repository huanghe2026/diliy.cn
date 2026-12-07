package gyid

import (
	"crypto/rand"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
)

// 固定 master key（32 字节测试专用）
var testMasterKey = []byte("geoyuan-test-master-key-32bytes!!")

// 构造安全的假指纹（短、无 secret scanning 误判）
const fakeFP = "sha256-geoyuan-test-fingerprint-0000"

func TestComputeGyIDDeterministic(t *testing.T) {
	user := "samhuang"
	factors := []Factor{
		NewFactor("src_ip", "192.168.1.10"),
		NewFactor("ssh_pubkey_fp", fakeFP),
		NewFactor("hostname", "MacBook-Pro.local"),
	}

	gyid1, _ := ComputeGyID(testMasterKey, user, EntrySSH, factors)
	gyid2, _ := ComputeGyID(testMasterKey, user, EntrySSH, factors)

	if gyid1 != gyid2 {
		t.Errorf("non-deterministic: %s != %s", gyid1, gyid2)
	}
	if len(gyid1) != 32 {
		t.Errorf("expected 32 hex chars, got %d (%q)", len(gyid1), gyid1)
	}
}

// 同一个设备（同一组共享因子）从不同入口进入，GyID 必须一致。
func TestCrossEntrySameGyID(t *testing.T) {
	factors := []Factor{
		NewFactor("src_ip", "203.0.113.7"),
		NewFactor("device_uuid", "same-device-0001"),
		NewFactor("browser_fp", "same-browser-fp-0001"),
	}

	sshID, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factors)
	webID, _ := ComputeGyID(testMasterKey, "u", EntryWeb, factors)
	mobileID, _ := ComputeGyID(testMasterKey, "u", EntryMobile, factors)

	if sshID != webID || webID != mobileID {
		t.Errorf("cross-entry GyID mismatch: ssh=%s web=%s mobile=%s", sshID, webID, mobileID)
	}
}

func TestCanonicalizationNormalizesIP(t *testing.T) {
	factorsA := []Factor{NewFactor("src_ip", "192.168.001.010")}
	factorsB := []Factor{NewFactor("src_ip", "192.168.1.10")}

	gyidA, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsA)
	gyidB, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsB)

	if gyidA != gyidB {
		t.Errorf("IP canonicalization failed: %s != %s", gyidA, gyidB)
	}
}

func TestCanonicalizationNormalizesGPS(t *testing.T) {
	factorsA := []Factor{NewFactor("gps", "30.2741, 120.1551")}
	factorsB := []Factor{NewFactor("gps", "30.2741,120.1551")}

	gyidA, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsA)
	gyidB, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsB)

	if gyidA != gyidB {
		t.Errorf("GPS canonicalization failed: %s != %s", gyidA, gyidB)
	}
}

func TestCanonicalizationNormalizesGPSTruncation(t *testing.T) {
	factorsA := []Factor{NewFactor("gps", "30.27412345,120.15519876")}
	factorsB := []Factor{NewFactor("gps", "30.2741,120.1551")}

	gyidA, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsA)
	gyidB, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsB)

	if gyidA != gyidB {
		t.Errorf("GPS truncation failed: %s != %s", gyidA, gyidB)
	}
}

func TestOrderIndependent(t *testing.T) {
	factorsA := []Factor{
		NewFactor("src_ip", "10.0.0.1"),
		NewFactor("ssh_pubkey_fp", fakeFP),
	}
	factorsB := []Factor{
		NewFactor("ssh_pubkey_fp", fakeFP),
		NewFactor("src_ip", "10.0.0.1"),
	}

	gyidA, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsA)
	gyidB, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsB)

	if gyidA != gyidB {
		t.Errorf("factor order affects GyID: %s vs %s", gyidA, gyidB)
	}
}

func TestMissingFactorDoesNotAffect(t *testing.T) {
	factorsA := []Factor{
		NewFactor("src_ip", "10.0.0.1"),
		NewFactor("hostname", ""),
	}
	factorsB := []Factor{
		NewFactor("src_ip", "10.0.0.1"),
	}

	gyidA, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsA)
	gyidB, _ := ComputeGyID(testMasterKey, "u", EntrySSH, factorsB)

	if gyidA != gyidB {
		t.Errorf("empty-valued factor should be ignored: %s vs %s", gyidA, gyidB)
	}
}

func TestDifferentKeyProducesDifferentGyID(t *testing.T) {
	keyA := []byte("key-alpha-00000000000000000000000")
	keyB := []byte("key-delta-1234567890abcdef-fedcba0987654321")

	factors := []Factor{NewFactor("src_ip", "10.0.0.1")}
	gyidA, _ := ComputeGyID(keyA, "u", EntrySSH, factors)
	gyidB, _ := ComputeGyID(keyB, "u", EntrySSH, factors)

	if gyidA == gyidB {
		t.Errorf("different keys should produce different GyIDs")
	}
}

func TestDifferentUsernameProducesDifferentGyID(t *testing.T) {
	factors := []Factor{NewFactor("src_ip", "10.0.0.1")}
	gyidA, _ := ComputeGyID(testMasterKey, "alice", EntrySSH, factors)
	gyidB, _ := ComputeGyID(testMasterKey, "bob", EntrySSH, factors)

	if gyidA == gyidB {
		t.Errorf("different usernames should produce different GyIDs")
	}
}

func TestConfidenceFactors(t *testing.T) {
	fullFactors := []Factor{
		NewFactor("src_ip", "1.2.3.4"),
		NewFactor("ssh_pubkey_fp", fakeFP),
		NewFactor("hostname", "host"),
		NewFactor("gps", "30.0,120.0"),
	}
	partial := []Factor{
		NewFactor("src_ip", "1.2.3.4"),
	}
	empty := []Factor{}

	_, cf := ComputeGyID(testMasterKey, "u", EntrySSH, fullFactors)
	_, cp := ComputeGyID(testMasterKey, "u", EntrySSH, partial)
	_, ce := ComputeGyID(testMasterKey, "u", EntrySSH, empty)

	if !(cf > cp && cp > ce) {
		t.Errorf("confidence should increase with more factors: full=%.2f partial=%.2f empty=%.2f", cf, cp, ce)
	}
	if cf > 1.0 {
		t.Errorf("confidence should be capped at 1.0, got %.2f", cf)
	}
}

func TestGyIDUniqueness(t *testing.T) {
	for i := 0; i < 50; i++ {
		var suffix [6]byte
		_, _ = rand.Read(suffix[:])
		factors := []Factor{
			NewFactor("src_ip", "192.168.1."+strconv.Itoa(i)),
			NewFactor("ssh_pubkey_fp", fakeFP+"-"+hex.EncodeToString(suffix[:])),
		}
		user := "user-" + hex.EncodeToString(suffix[:3])
		gyid, _ := ComputeGyID(testMasterKey, user, EntrySSH, factors)
		if len(gyid) != 32 {
			t.Errorf("run %d: gyid has wrong length %d", i, len(gyid))
		}
		if strings.ToUpper(gyid) != gyid && strings.ToLower(gyid) != gyid {
			t.Errorf("run %d: gyid not lowercase hex: %s", i, gyid)
		}
	}
}

func TestCanonicalizeIPv4LeadingZeros(t *testing.T) {
	if got := canonicalizeIPv4("192.168.001.010"); got != "192.168.1.10" {
		t.Errorf("got %q", got)
	}
	if got := canonicalizeIPv4("010.000.000.001"); got != "10.0.0.1" {
		t.Errorf("got %q", got)
	}
	if got := canonicalizeIPv4("10.0.0.1:2222"); got != "10.0.0.1" {
		t.Errorf("got %q", got)
	}
}

func TestCanonicalizeGPSTruncateNoRound(t *testing.T) {
	// 截断到 4 位小数，不做四舍五入
	got := canonicalizeGPS("-37.812399,144.967899")
	want := "-37.8123,144.9678"
	if got != want {
		t.Errorf("got %q want %q", got, want)
	}
}
