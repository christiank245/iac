package main

import (
	"k8s/cluster"
	"k8s/compartment"
	"k8s/network"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi/config"
)

func main() {
	pulumi.Run(func(ctx *pulumi.Context) error {
		stackName := ctx.Stack()

		cfg := config.New(ctx, "")
		budgetAlertReceipient := cfg.Require("budgetAlertReceipient")
		kubernetesVersion := cfg.Require("kubernetesVersion")

		ociConfig := config.New(ctx, "oci")
		tenancyOcid := ociConfig.Require("tenancyOcid")

		compartment, err := compartment.NewOKECompartment(ctx, stackName, &compartment.OKECompartmentArgs{
			BudgetAlertReceipient: pulumi.String(budgetAlertReceipient),
			TenancyOCID:           pulumi.String(tenancyOcid),
		})
		if err != nil {
			return err
		}

		network, err := network.NewOKENetwork(ctx, stackName, &network.OKENetworkArgs{
			CompartmentID: compartment.Compartment.ID(),
		})
		if err != nil {
			return err
		}

		_, err = cluster.NewOkeCluster(ctx, stackName, &cluster.OKEClusterArgs{
			CompartmentID:     compartment.Compartment.ID(),
			KubernetesVersion: pulumi.String(kubernetesVersion),
			VcnID:             network.Vcn.ID(),
			ClusterSubnetID:   network.ClusterSubnet.ID(),
			NodeSubnetID:      network.NodeSubnet.ID(),
		})
		if err != nil {
			return err
		}

		return nil
	})
}
