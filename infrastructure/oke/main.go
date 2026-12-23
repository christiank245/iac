package main

import (
	"k8s/cluster"
	"k8s/compartment"
	"k8s/network"
	"k8s/vault"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		stackName := ctx.Stack()

		cfg := config.New(ctx, "")
		budgetAlertRecipient := cfg.Get("budgetAlertRecipient")
		if budgetAlertRecipient == "" {
			budgetAlertRecipient = cfg.Require("budgetAlertReceipient")
		}
		kubernetesVersion := cfg.Require("kubernetesVersion")

		ociConfig := config.New(ctx, "oci")
		tenancyOcid := ociConfig.Require("tenancyOcid")

		var parentCompartmentID pulumi.StringInput
		if parentOcid := cfg.Get("parentCompartmentOcid"); parentOcid != "" {
			parentCompartmentID = pulumi.String(parentOcid)
		}

		comp, err := compartment.NewOKECompartment(ctx, stackName, &compartment.OKECompartmentArgs{
			TenancyOCID:          pulumi.String(tenancyOcid),
			ParentCompartmentID:  parentCompartmentID,
			BudgetAlertRecipient: pulumi.String(budgetAlertRecipient),
			BudgetAmount:         cfg.GetInt("budgetAmount"),
			BudgetThreshold:      cfg.GetFloat64("budgetThreshold"),
		})
		if err != nil {
			return err
		}

		net, err := network.NewOKENetwork(ctx, stackName, &network.OKENetworkArgs{
			CompartmentID:     comp.Compartment.ID(),
			VcnCidr:           cfg.Get("vcnCidr"),
			ClusterSubnetCidr: cfg.Get("clusterSubnetCidr"),
			NodeSubnetCidr:    cfg.Get("nodeSubnetCidr"),
			LbSubnetCidr:      cfg.Get("lbSubnetCidr"),
		})
		if err != nil {
			return err
		}

		oke, err := cluster.NewOkeCluster(ctx, stackName, &cluster.OKEClusterArgs{
			CompartmentID:          comp.Compartment.ID(),
			KubernetesVersion:      pulumi.String(kubernetesVersion),
			VcnID:                  net.Vcn.ID(),
			ClusterSubnetID:        net.ClusterSubnet.ID(),
			NodeSubnetID:           net.NodeSubnet.ID(),
			LbSubnetID:             net.LbSubnet.ID(),
			ClusterType:            cfg.Get("clusterType"),
			PodsCidr:               cfg.Get("podsCidr"),
			ServicesCidr:           cfg.Get("servicesCidr"),
			NodeShape:              cfg.Get("nodeShape"),
			NodeCount:              cfg.GetInt("nodeCount"),
			NodeOcpus:              cfg.GetFloat64("nodeOcpus"),
			NodeMemoryInGbs:        cfg.GetFloat64("nodeMemoryInGbs"),
			BootVolumeSizeInGbs:    cfg.Get("bootVolumeSizeInGbs"),
			OperatingSystem:        cfg.Get("operatingSystem"),
			OperatingSystemVersion: cfg.Get("operatingSystemVersion"),
		})
		if err != nil {
			return err
		}

		okeVault, err := vault.NewOKEVault(ctx, stackName, &vault.OKEVaultArgs{
			TenancyOCID:       pulumi.String(tenancyOcid),
			CompartmentID:     comp.Compartment.ID(),
			VaultType:         cfg.Get("vaultType"),
			KeyProtectionMode: cfg.Get("keyProtectionMode"),
			KeyLength:         cfg.GetInt("keyLength"),
		})
		if err != nil {
			return err
		}

		ctx.Export("compartmentId", comp.Compartment.ID())
		ctx.Export("vcnId", net.Vcn.ID())
		ctx.Export("clusterId", oke.Cluster.ID())
		ctx.Export("nodePoolId", oke.ClusterNodePool.ID())
		ctx.Export("vaultId", okeVault.Vault.ID())
		ctx.Export("masterKeyId", okeVault.MasterKey.ID())
		ctx.Export("kubeconfig", oke.KubeConfig)

		return nil
	})
}
