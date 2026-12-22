package compartment

import (
	"fmt"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/budget"
	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/identity"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKECompartmentArgs struct {
	TenancyOCID          pulumi.StringInput
	ParentCompartmentID  pulumi.StringInput
	BudgetAlertRecipient pulumi.StringInput
	BudgetAmount         int
	BudgetThreshold      float64
}

type OKECompartment struct {
	pulumi.ResourceState

	Compartment *identity.Compartment
	Budget      *budget.Budget
	Rule        *budget.Rule
}

func NewOKECompartment(ctx *pulumi.Context, name string, args *OKECompartmentArgs, opts ...pulumi.ResourceOption) (*OKECompartment, error) {
	component := &OKECompartment{}
	if err := ctx.RegisterComponentResource("oke:compartment:OKECompartment", name, component, opts...); err != nil {
		return nil, err
	}

	parentID := args.ParentCompartmentID
	if parentID == nil {
		parentID = args.TenancyOCID
	}

	budgetAmount := args.BudgetAmount
	if budgetAmount <= 0 {
		budgetAmount = 1
	}

	budgetThreshold := args.BudgetThreshold
	if budgetThreshold <= 0 {
		budgetThreshold = 10
	}

	childOpts := pulumi.Parent(component)

	okeCompartment, err := identity.NewCompartment(ctx, fmt.Sprintf("%s-compartment", name), &identity.CompartmentArgs{
		CompartmentId: parentID,
		Name:          pulumi.String(name),
		Description:   pulumi.String(fmt.Sprintf("compartment for kubernetes %s cluster", name)),
		EnableDelete:  pulumi.Bool(true),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Compartment = okeCompartment

	// Budgets are always created against the tenancy (root compartment); the
	// compartment(s) whose spend is tracked are specified via Targets/TargetType
	// below. Passing a sub-compartment OCID here causes OCI to reject the
	// request with "Invalid compartmentId".
	okeBudget, err := budget.NewBudget(ctx, fmt.Sprintf("%s-budget", name), &budget.BudgetArgs{
		CompartmentId: args.TenancyOCID,
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-monthly-budget", name)),
		Description:   pulumi.String(fmt.Sprintf("Monthly budget of $%d for OKE cluster %s", budgetAmount, name)),
		Amount:        pulumi.Int(budgetAmount),
		ResetPeriod:   pulumi.String("MONTHLY"),
		TargetType:    pulumi.String("COMPARTMENT"),
		Targets:       pulumi.StringArray{okeCompartment.ID()},
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Budget = okeBudget

	okeRule, err := budget.NewRule(ctx, fmt.Sprintf("%s-budget-alert-rule", name), &budget.RuleArgs{
		BudgetId:      okeBudget.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-forecast-exceeds-%.0f-percent", name, budgetThreshold)),
		Description:   pulumi.String(fmt.Sprintf("Alert when forecasted spend for %s exceeds %.0f%% of the $%d budget", name, budgetThreshold, budgetAmount)),
		Type:          pulumi.String("FORECAST"),
		Threshold:     pulumi.Float64(budgetThreshold),
		ThresholdType: pulumi.String("PERCENTAGE"),
		Recipients:    args.BudgetAlertRecipient,
		Message:       pulumi.String(fmt.Sprintf("OCI forecast spend for %s > %.0f%% of budget", name, budgetThreshold)),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Rule = okeRule

	if err := ctx.RegisterResourceOutputs(component, pulumi.Map{
		"compartmentId": okeCompartment.ID(),
		"budgetId":      okeBudget.ID(),
		"ruleId":        okeRule.ID(),
	}); err != nil {
		return nil, err
	}

	return component, nil
}
