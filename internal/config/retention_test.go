package config

import "testing"

func TestRetentionRoofClampsUnlimitedToTheRoof(t *testing.T) {
	// 0 means "never expire". Under a roof that is not an option, so it must
	// become the roof rather than silently staying infinite.
	c := &Config{BotRetentionDays: 0, BotIPRetentionDays: 0, BotRetentionMaxDays: 365}
	c.applyRetentionRoof()
	if c.BotRetentionDays != 365 {
		t.Errorf("row retention = %d, want 365", c.BotRetentionDays)
	}
	if c.BotIPRetentionDays != 365 {
		t.Errorf("ip retention = %d, want 365", c.BotIPRetentionDays)
	}
}

func TestRetentionRoofClampsExcessiveValues(t *testing.T) {
	c := &Config{BotRetentionDays: 3650, BotIPRetentionDays: 900, BotRetentionMaxDays: 365}
	c.applyRetentionRoof()
	if c.BotRetentionDays != 365 || c.BotIPRetentionDays != 365 {
		t.Errorf("got row=%d ip=%d, want both 365", c.BotRetentionDays, c.BotIPRetentionDays)
	}
}

func TestRetentionRoofLeavesSaneValuesAlone(t *testing.T) {
	c := &Config{BotRetentionDays: 180, BotIPRetentionDays: 30, BotRetentionMaxDays: 365}
	c.applyRetentionRoof()
	if c.BotRetentionDays != 180 || c.BotIPRetentionDays != 30 {
		t.Errorf("got row=%d ip=%d, want 180/30", c.BotRetentionDays, c.BotIPRetentionDays)
	}
}

// Removing the roof is the deliberate escape hatch, and it must actually work:
// otherwise "keep forever" would be unreachable.
func TestRoofZeroMeansNoLimit(t *testing.T) {
	c := &Config{BotRetentionDays: 0, BotIPRetentionDays: 0, BotRetentionMaxDays: 0}
	c.applyRetentionRoof()
	if c.BotRetentionDays != 0 || c.BotIPRetentionDays != 0 {
		t.Errorf("got row=%d ip=%d, want both 0 (unlimited)", c.BotRetentionDays, c.BotIPRetentionDays)
	}
}

// Scrubbing an address after its row has been deleted is a no-op that reads
// like a working setting, so it is clamped to match.
func TestIPRetentionCannotOutliveRowRetention(t *testing.T) {
	c := &Config{BotRetentionDays: 90, BotIPRetentionDays: 200, BotRetentionMaxDays: 365}
	c.applyRetentionRoof()
	if c.BotIPRetentionDays != 90 {
		t.Errorf("ip retention = %d, want clamped to 90", c.BotIPRetentionDays)
	}
}

// parseIntAllowZero must keep 0 rather than substituting the default, which is
// what makes "disabled" expressible at all.
func TestParseIntAllowZeroKeepsZero(t *testing.T) {
	if got := parseIntAllowZero("0", 30); got != 0 {
		t.Errorf("parseIntAllowZero(\"0\", 30) = %d, want 0", got)
	}
	if got := parseIntAllowZero("", 30); got != 30 {
		t.Errorf("empty should fall back to default, got %d", got)
	}
	if got := parseIntAllowZero("-5", 30); got != 30 {
		t.Errorf("negative should fall back to default, got %d", got)
	}
	if got := parseIntAllowZero("45", 30); got != 45 {
		t.Errorf("valid value lost, got %d", got)
	}
	// The original parseInt must stay strict, since other settings rely on it
	// treating 0 as a mistake.
	if got := parseInt("0", 500); got != 500 {
		t.Errorf("parseInt(\"0\", 500) = %d, want 500", got)
	}
}
