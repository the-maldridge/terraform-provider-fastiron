package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/the-maldridge/terraform-provider-fastiron/internal/client"
)

// portType is the element type of port sets: a string holding a
// "unit/slot/port" reference such as "1/1/12". On the wire it is a plain
// string.
//
// Its values compare by canonical reference (semantic equality), so
// "01/1/12" in configuration and "1/1/12" read back from the switch are
// the same port. When the framework sees a semantically equal value on
// Read or apply it keeps the prior spelling, which keeps the configured
// spelling in state and avoids a perpetual diff.
type portType struct {
	basetypes.StringType
}

var _ basetypes.StringTypable = portType{}

func (t portType) Equal(o attr.Type) bool {
	_, ok := o.(portType)
	return ok
}

func (t portType) String() string { return "portType" }

func (t portType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return portValue{StringValue: in}, nil
}

func (t portType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	v, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}
	sv, ok := v.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type %T", v)
	}
	out, diags := t.ValueFromString(ctx, sv)
	if diags.HasError() {
		return nil, fmt.Errorf("converting StringValue to portValue: %v", diags)
	}
	return out, nil
}

func (t portType) ValueType(context.Context) attr.Value { return portValue{} }

// portValue is a value of portType.
type portValue struct {
	basetypes.StringValue
}

var _ basetypes.StringValuableWithSemanticEquals = portValue{}

func (v portValue) Type(context.Context) attr.Type { return portType{} }

func (v portValue) Equal(o attr.Value) bool {
	other, ok := o.(portValue)
	return ok && v.StringValue.Equal(other.StringValue)
}

// StringSemanticEquals reports whether both values name the same port
// once canonicalized ("01/1/12" == "1/1/12"). Values that do not parse
// fall back to exact comparison.
func (v portValue) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	nv, ok := newValuable.(portValue)
	if !ok {
		diags.AddError("Semantic equality check error",
			fmt.Sprintf("expected portValue, got %T; this is a bug in the provider", newValuable))
		return false, diags
	}
	a, errA := client.ParsePortRef(v.ValueString())
	b, errB := client.ParsePortRef(nv.ValueString())
	if errA != nil || errB != nil {
		return v.ValueString() == nv.ValueString(), diags
	}
	return a == b, diags
}

// uniquePorts rejects a port set that names the same port twice under
// different spellings, such as ["1/1/1", "01/1/1"]. A set already
// removes exact duplicates; these would otherwise reach the switch as
// one port while state held two.
type uniquePorts struct{}

var _ validator.Set = uniquePorts{}

func (uniquePorts) Description(context.Context) string {
	return "each port must be listed only once, regardless of spelling"
}

func (v uniquePorts) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (uniquePorts) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	seen := make(map[string]string)
	for _, e := range req.ConfigValue.Elements() {
		sv, ok := e.(basetypes.StringValuable)
		if !ok || e.IsNull() || e.IsUnknown() {
			continue
		}
		s, diags := sv.ToStringValue(context.Background())
		if diags.HasError() {
			continue
		}
		raw := s.ValueString()
		ref, err := client.ParsePortRef(raw)
		if err != nil {
			// Reported by the element validator.
			continue
		}
		if prev, dup := seen[ref]; dup {
			resp.Diagnostics.AddAttributeError(req.Path, "Duplicate port",
				fmt.Sprintf("%s lists port %s twice (as %q and %q); list each port once", req.Path, ref, prev, raw))
			continue
		}
		seen[ref] = raw
	}
}

// validatePort checks that s is a port reference such as "1/1/12".
func validatePort(s string) error {
	_, err := client.ParsePortRef(s)
	return err
}

// portSetAttribute is a set of ports that defaults to empty. Use it for
// every attribute holding ports, so they all compare semantically.
func portSetAttribute(desc string) schema.SetAttribute {
	return schema.SetAttribute{
		ElementType: portType{},
		Optional:    true,
		Computed:    true,
		Default:     setdefault.StaticValue(types.SetValueMust(portType{}, []attr.Value{})),
		Description: desc,
		Validators: []validator.Set{
			setvalidator.ValueStringsAre(stringFunc{
				desc:  "must be a port of the form unit/slot/port, such as 1/1/12",
				check: validatePort,
			}),
			uniquePorts{},
		},
	}
}
