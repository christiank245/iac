package vault

import (
	"fmt"
	"net"
	"net/url"
	"time"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/kms"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKEVaultArgs struct {
	CompartmentID     pulumi.StringInput
	VaultType         string
	KeyProtectionMode string
	KeyLength         int
}

type OKEVault struct {
	pulumi.ResourceState

	Vault     *kms.Vault
	MasterKey *kms.Key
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

	if err := ctx.RegisterResourceOutputs(component, pulumi.Map{
		"vaultId":            okeVault.ID(),
		"managementEndpoint": okeVault.ManagementEndpoint,
		"cryptoEndpoint":     okeVault.CryptoEndpoint,
		"masterKeyId":        masterKey.ID(),
	}); err != nil {
		return nil, err
	}

	return component, nil
}
