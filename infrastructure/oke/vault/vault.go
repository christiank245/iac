package vault

import (
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/identity"
	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/kms"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKEVaultArgs struct {
	TenancyOCID       pulumi.StringInput
	CompartmentID     pulumi.StringInput
	VaultType         string
	KeyProtectionMode string
	KeyLength         int
}

type OKEVault struct {
	pulumi.ResourceState

	Vault        *kms.Vault
	MasterKey    *kms.Key
	DynamicGroup *identity.DynamicGroup
	Policy       *identity.Policy
}

func NewOKEVault(ctx *pulumi.Context, name string, args *OKEVaultArgs, opts ...pulumi.ResourceOption) (*OKEVault, error) {
	component := &OKEVault{}
	if err := ctx.RegisterComponentResource("oke:vault:OKEVault", name, component, opts...); err != nil {
		return nil, err
	}

	vaultType := args.VaultType
	if vaultType == "" {
		vaultType = "DEFAULT"
	}

	protectionMode := args.KeyProtectionMode
	if protectionMode == "" {
		protectionMode = "SOFTWARE"
	}

	keyLength := args.KeyLength
	if keyLength <= 0 {
		keyLength = 32 // 256-bit AES
	}

	childOpts := pulumi.Parent(component)

	okeVault, err := kms.NewVault(ctx, fmt.Sprintf("%s-vault", name), &kms.VaultArgs{
		CompartmentId: args.CompartmentID,
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-vault", name)),
		VaultType:     pulumi.String(vaultType),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Vault = okeVault

	// OCI creates a unique per-vault hostname (<id>-management.kms.<region>.oraclecloud.com)
	// whose DNS record can take 15-60s to propagate after the Vault becomes ACTIVE.
	// Wait until the hostname resolves before invoking kms.NewKey.
	readyManagementEndpoint := okeVault.ManagementEndpoint.ApplyT(func(endpoint string) (string, error) {
		if ctx.DryRun() {
			return endpoint, nil
		}
		u, err := url.Parse(endpoint)
		if err != nil || u.Hostname() == "" {
			return endpoint, nil
		}
		host := u.Hostname()
		deadline := time.Now().Add(2 * time.Minute)
		for {
			if addrs, err := net.LookupHost(host); err == nil && len(addrs) > 0 {
				return endpoint, nil
			}
			if time.Now().After(deadline) {
				return "", fmt.Errorf("timed out waiting for vault management endpoint DNS %s to resolve", host)
			}
			time.Sleep(5 * time.Second)
		}
	}).(pulumi.StringOutput)

	masterKey, err := kms.NewKey(ctx, fmt.Sprintf("%s-master-key", name), &kms.KeyArgs{
		CompartmentId:      args.CompartmentID,
		DisplayName:        pulumi.String(fmt.Sprintf("oke-%s-master-key", name)),
		ManagementEndpoint: readyManagementEndpoint,
		ProtectionMode:     pulumi.String(protectionMode),
		KeyShape: &kms.KeyKeyShapeArgs{
			Algorithm: pulumi.String("AES"),
			Length:    pulumi.Int(keyLength),
		},
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.MasterKey = masterKey

	// Dynamic group matching all OKE worker node instances in this compartment
	dynamicGroup, err := identity.NewDynamicGroup(ctx, fmt.Sprintf("%s-nodes-dg", name), &identity.DynamicGroupArgs{
		CompartmentId: args.TenancyOCID,
		Name:          pulumi.String(fmt.Sprintf("oke-%s-nodes-dg", name)),
		Description:   pulumi.String(fmt.Sprintf("Dynamic group for OKE worker nodes in %s compartment", name)),
		MatchingRule:  pulumi.Sprintf("ALL {instance.compartment.id = '%s'}", args.CompartmentID),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.DynamicGroup = dynamicGroup

	// IAM policy allowing the node dynamic group (InstancePrincipal) to manage secrets and use KMS keys in this compartment
	policy, err := identity.NewPolicy(ctx, fmt.Sprintf("%s-vault-policy", name), &identity.PolicyArgs{
		CompartmentId: args.CompartmentID,
		Name:          pulumi.String(fmt.Sprintf("oke-%s-vault-policy", name)),
		Description:   pulumi.String(fmt.Sprintf("Allow OKE nodes in %s to manage secrets and use keys in OCI Vault", name)),
		Statements: pulumi.StringArray{
			pulumi.Sprintf("Allow dynamic-group %s to manage secret-family in compartment id %s", dynamicGroup.Name, args.CompartmentID),
			pulumi.Sprintf("Allow dynamic-group %s to use keys in compartment id %s", dynamicGroup.Name, args.CompartmentID),
			pulumi.Sprintf("Allow dynamic-group %s to use key-delegate in compartment id %s", dynamicGroup.Name, args.CompartmentID),
			pulumi.Sprintf("Allow dynamic-group %s to use vaults in compartment id %s", dynamicGroup.Name, args.CompartmentID),
		},
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Policy = policy

	if err := ctx.RegisterResourceOutputs(component, pulumi.Map{
		"vaultId":            okeVault.ID(),
		"managementEndpoint": okeVault.ManagementEndpoint,
		"cryptoEndpoint":     okeVault.CryptoEndpoint,
		"masterKeyId":        masterKey.ID(),
		"dynamicGroupId":     dynamicGroup.ID(),
		"policyId":           policy.ID(),
	}); err != nil {
		return nil, err
	}

	return component, nil
}
