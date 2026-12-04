package compartment

import (
	"fmt"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/budget"
	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/identity"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKECompartmentArgs struct {
	BudgetAlertReceipient pulumi.StringInput
	TenancyOCID           pulumi.StringInput
}

type OKECompartment struct {
	Compartment *identity.Compartment
	Budget      *budget.Budget
	Rule        *budget.Rule
}

func NewOKECompartment(ctx *pulumi.Context, name string, args *OKECompartmentArgs, opts ...pulumi.ResourceOption) (*OKECompartment, error) {
	component := &OKECompartment{}

	okeCompartment, err := identity.NewCompartment(ctx, "oke-compartment", &identity.CompartmentArgs{
		Name:         pulumi.String(name),
		Description:  pulumi.String(fmt.Sprintf("compartment for kubernetes %s cluster", name)),
		EnableDelete: pulumi.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	component.Compartment = okeCompartment

	// Budgets are always created against the tenancy (root compartment); the
	// compartment(s) whose spend is tracked are specified via Targets/TargetType
	// below. Passing a sub-compartment OCID here causes OCI to reject the
	// request with "Invalid compartmentId".

	okeBudget, err := budget.NewBudget(ctx, "oke-budget", &budget.BudgetArgs{
		CompartmentId: args.TenancyOCID,
		DisplayName:   pulumi.String("oke-1usd-monthly-budget"),
		Description:   pulumi.String("Budget of $1 for OKE cluster with 10% forecast alert"),
		Amount:        pulumi.Int(1),
		ResetPeriod:   pulumi.String("MONTHLY"),
		TargetType:    pulumi.String("COMPARTMENT"),
		Targets:       pulumi.StringArray{okeCompartment.ID()},
	})
	if err != nil {
		return nil, err
	}
	component.Compartment = okeCompartment

	okeRule, err := budget.NewRule(ctx, "test_alert_rule", &budget.RuleArgs{
		BudgetId:      okeBudget.ID(),
		DisplayName:   pulumi.String("forecast-exceeds-10-percent"),
		Description:   pulumi.String("Alert when forecasted spend exceeds 10% of the $1 budget"),
		Type:          pulumi.String("FORECAST"),
		Threshold:     pulumi.Float64(10), // 10%
		ThresholdType: pulumi.String("PERCENTAGE"),
		Recipients:    args.BudgetAlertReceipient,
		Message:       pulumi.String("OCI forecast spend > 10% of budget"),
	})
	if err != nil {
		return nil, err
	}
	component.Rule = okeRule

	return component, nil
}
