package diff

import (
	"slices"
	"testing"
)

// Mirrored under spec/ (the root's, a pack's), a controller's request spec,
// __tests__. Not those of another pack, nor another name
func TestSpecPairs(t *testing.T) {
	for _, c := range []struct {
		code, spec string
		pair       bool
	}{
		{"app/models/invoice.rb", "spec/models/invoice_spec.rb", true},
		{"packs/tax/app/services/refresh.rb", "packs/tax/spec/services/refresh_spec.rb", true},
		{"packs/a/b/app/lib/x.rb", "packs/a/b/spec/lib/x_spec.rb", true},
		{"lib/money.rb", "spec/lib/money_spec.rb", true},
		{"app/controllers/tax/returns_controller.rb", "spec/requests/tax/returns_controller_spec.rb", true},
		{"app/controllers/tax/returns_controller.rb", "spec/controllers/tax/returns_controller_spec.rb", true},
		{"app/javascript/pages/Foo.tsx", "app/javascript/pages/Foo.spec.tsx", true},
		{"app/javascript/pages/foo.ts", "app/javascript/pages/__tests__/foo.test.ts", true},
		{"src/Foo.tsx", "src/Foo.test.ts", true},
		{"packs/tax/app/services/refresh.rb", "packs/vat/spec/services/refresh_spec.rb", false},
		{"app/models/invoice.rb", "spec/models/invoice_line_spec.rb", false},
		{"app/models/invoice.rb", "spec/services/invoice_spec.rb", false},
		{"app/javascript/pages/Foo.tsx", "app/javascript/Foo.spec.tsx", false},
		{"store/ledger.go", "store/ledger_test.go", true},
		{"main.go", "main_test.go", true},
		{"store/ledger.go", "store/ledger_edge_test.go", true},
		{"store/ledger.go", "main/ledger_test.go", false},
		{"store/ledger.go", "store/ledgers_test.go", false},
	} {
		got := slices.ContainsFunc(specKeys(c.spec), func(k string) bool { return slices.Contains(codeKeys(c.code), k) })
		if got != c.pair {
			t.Errorf("%s, %s: %v (%q, %q)", c.code, c.spec, got, codeKeys(c.code), specKeys(c.spec))
		}
	}
}
