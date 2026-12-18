package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCheckDiskSizeGrowOnly(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		state     types.Int64
		plan      types.Int64
		wantError bool
	}{
		"create":        {state: types.Int64Null(), plan: types.Int64Value(80)},
		"grow":          {state: types.Int64Value(80), plan: types.Int64Value(120)},
		"same":          {state: types.Int64Value(80), plan: types.Int64Value(80)},
		"shrink":        {state: types.Int64Value(120), plan: types.Int64Value(80), wantError: true},
		"plan unknown":  {state: types.Int64Value(120), plan: types.Int64Unknown()},
		"plan null":     {state: types.Int64Value(120), plan: types.Int64Null()},
		"state unknown": {state: types.Int64Unknown(), plan: types.Int64Value(80)},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			diags := checkDiskSizeGrowOnly(tc.state, tc.plan)
			if got := diags.HasError(); got != tc.wantError {
				t.Fatalf("HasError() = %v, want %v: %v", got, tc.wantError, diags)
			}
		})
	}
}
