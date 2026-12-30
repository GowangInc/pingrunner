package policy

import "testing"

func TestBilling(t *testing.T) {
	for _, name := range []string{"2x", "2X", "2×", "×2", "2.0x", "2倍", "2.00 X", "(２Ｘ)", "US | 2x | 01", "香港2倍", "x2.0", "2✕"} {
		if rate, why := Billing(name, ""); rate != "2" || why == "" {
			t.Errorf("missed %q: %s", name, rate)
		}
	}
	for name, want := range map[string]string{"02": "1", "0.2×": "0.2", "12×": "12", "5×": "5", "Phoenix 02": "1", "x12": "12", "02 | 0.5x": "0.5", "0.25X": "0.25"} {
		if rate, why := Billing(name, ""); why != "" || rate != want {
			t.Errorf("%q produced %q, %q", name, rate, why)
		}
	}
	for _, name := range []string{"2×", "5x", "0.5x"} {
		if _, why := Billing(name, "1"); why == "" {
			t.Fatal("trusted conflicting billing")
		}
	}
	if RegionHint("US via Hong Kong") != "" || RegionHint("香港 02") != "HK" || RegionHint("美国 09") != "US" {
		t.Fatal("ambiguous or missing country hint")
	}
}

func TestFavoritesAreNotAnOpenFallback(t *testing.T) {
	p := testPlan()
	for _, name := range []string{"US", "HK", "JP"} {
		p.Regions[name] = true
		p.Servers[0].Region = name
		p.Servers[0].Rate, p.Servers[0].Exclusion = Billing("02 | 2X", "")
		p.Stars[p.Servers[0].ID] = true
		if p.Favorite(p.Servers[0]) || !p.Resolve("region:"+name, "").Blocked || !p.Resolve("fav:a", "").Blocked {
			t.Fatal("double-rate server entered a protected route")
		}
		if got := p.Resolve("server:a", ""); got.Blocked || got.Server != "a" {
			t.Fatal("explicit All Servers selection should remain available")
		}
	}
	p = testPlan()
	p.Servers[0].Eligible = false
	if !p.Resolve("region:US", "").Blocked {
		t.Fatal("ignored provider Auto eligibility")
	}
	p.Servers[0].Verified = false
	if !p.Resolve("server:a", "").Blocked {
		t.Fatal("unchecked identity was accepted")
	}
}
