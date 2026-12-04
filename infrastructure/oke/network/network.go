package network

import (
	"fmt"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/core"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKENetworkArgs struct {
	CompartmentID pulumi.StringInput
}

type OKENetwork struct {
	pulumi.ResourceState

	Vcn                 *core.Vcn
	InternetGateway     *core.InternetGateway
	PublicRouteTable    *core.RouteTable
	ClusterSecurityList *core.SecurityList
	ClusterSubnet       *core.Subnet
	NodeSubnet          *core.Subnet
}

func NewOKENetwork(ctx *pulumi.Context, name string, args *OKENetworkArgs, opts ...pulumi.ResourceOption) (*OKENetwork, error) {
	component := OKENetwork{}

	vcn, err := core.NewVcn(ctx, "oke-vcn", &core.VcnArgs{
		CompartmentId: args.CompartmentID,
		CidrBlocks:    pulumi.StringArray{pulumi.String("10.0.0.0/16")},
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-vcn", name)),
		DnsLabel:      pulumi.String(fmt.Sprintf("%svcn", name)),
	})
	if err != nil {
		return nil, err
	}
	component.Vcn = vcn

	internetGateway, err := core.NewInternetGateway(ctx, "oke-igw", &core.InternetGatewayArgs{
		CompartmentId: args.CompartmentID,
		VcnId:         vcn.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-igw", name)),
		Enabled:       pulumi.Bool(true),
	})
	if err != nil {
		return nil, err
	}
	component.InternetGateway = internetGateway

	publicRouteTable, err := core.NewRouteTable(ctx, "oke-public-rt", &core.RouteTableArgs{
		CompartmentId: args.CompartmentID,
		VcnId:         vcn.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-public-rt", name)),
		RouteRules: core.RouteTableRouteRuleArray{
			&core.RouteTableRouteRuleArgs{
				Destination:     pulumi.String("0.0.0.0/0"),
				NetworkEntityId: internetGateway.ID(),
				DestinationType: pulumi.String("CIDR_BLOCK"),
			},
		},
	})
	if err != nil {
		return nil, err
	}
	component.PublicRouteTable = publicRouteTable

	// Security list for control plane + nodes (simplified; tighten for prod).
	clusterSecurityList, err := core.NewSecurityList(ctx, "oke-cluster-sl", &core.SecurityListArgs{
		CompartmentId: args.CompartmentID,
		VcnId:         vcn.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-cluster-sl", name)),
		EgressSecurityRules: core.SecurityListEgressSecurityRuleArray{
			&core.SecurityListEgressSecurityRuleArgs{
				Protocol:    pulumi.String("all"),
				Destination: pulumi.String("0.0.0.0/0"),
			},
		},
		IngressSecurityRules: core.SecurityListIngressSecurityRuleArray{
			// Kubernetes API
			&core.SecurityListIngressSecurityRuleArgs{
				Protocol: pulumi.String("6"), // TCP
				Source:   pulumi.String("0.0.0.0/0"),
				TcpOptions: &core.SecurityListIngressSecurityRuleTcpOptionsArgs{
					Min: pulumi.Int(6443),
					Max: pulumi.Int(6443),
				},
			},
			// Node-to-node
			&core.SecurityListIngressSecurityRuleArgs{
				Protocol: pulumi.String("all"),
				Source:   pulumi.String("10.0.0.0/16"),
			},
			// NodePort range
			&core.SecurityListIngressSecurityRuleArgs{
				Protocol: pulumi.String("6"),
				Source:   pulumi.String("0.0.0.0/0"),
				TcpOptions: &core.SecurityListIngressSecurityRuleTcpOptionsArgs{
					Min: pulumi.Int(30000),
					Max: pulumi.Int(32767),
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}
	component.ClusterSecurityList = clusterSecurityList

	// Subnet for cluster endpoint
	clusterSubnet, err := core.NewSubnet(ctx, "oke-cluster-subnet", &core.SubnetArgs{
		CompartmentId:          args.CompartmentID,
		VcnId:                  vcn.ID(),
		CidrBlock:              pulumi.String("10.0.1.0/24"),
		DisplayName:            pulumi.String(fmt.Sprintf("oke-%s-cluster-subnet", name)),
		DnsLabel:               pulumi.String(fmt.Sprintf("%scluster", name)),
		RouteTableId:           publicRouteTable.ID(),
		SecurityListIds:        pulumi.StringArray{clusterSecurityList.ID()},
		ProhibitPublicIpOnVnic: pulumi.Bool(false),
	})
	if err != nil {
		return nil, err
	}
	component.ClusterSubnet = clusterSubnet

	// Subnet for worker nodes
	nodeSubnet, err := core.NewSubnet(ctx, "oke-node-subnet", &core.SubnetArgs{
		CompartmentId:          args.CompartmentID,
		VcnId:                  vcn.ID(),
		CidrBlock:              pulumi.String("10.0.2.0/24"),
		DisplayName:            pulumi.String(fmt.Sprintf("oke-%s-node-subnet", name)),
		DnsLabel:               pulumi.String(fmt.Sprintf("%snodes", name)),
		RouteTableId:           publicRouteTable.ID(),
		SecurityListIds:        pulumi.StringArray{clusterSecurityList.ID()},
		ProhibitPublicIpOnVnic: pulumi.Bool(false),
	})
	if err != nil {
		return nil, err
	}
	component.NodeSubnet = nodeSubnet

	return &component, nil
}
