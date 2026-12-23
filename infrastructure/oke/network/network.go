package network

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/core"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKENetworkArgs struct {
	CompartmentID     pulumi.StringInput
	VcnCidr           string
	ClusterSubnetCidr string
	NodeSubnetCidr    string
	LbSubnetCidr      string
}

type OKENetwork struct {
	pulumi.ResourceState

	Vcn                 *core.Vcn
	InternetGateway     *core.InternetGateway
	NatGateway          *core.NatGateway
	PublicRouteTable    *core.RouteTable
	PrivateRouteTable   *core.RouteTable
	ClusterSecurityList *core.SecurityList
	ClusterSubnet       *core.Subnet
	NodeSubnet          *core.Subnet
	LbSubnet            *core.Subnet
}

// sanitizeDNSLabel formats a valid OCI DNS label (lowercase alphanumeric, starts with a letter, <= 15 chars).
func sanitizeDNSLabel(prefix, suffix string) string {
	clean := func(s string) string {
		var b strings.Builder
		for _, r := range strings.ToLower(s) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			}
		}
		return b.String()
	}

	p := clean(prefix)
	s := clean(suffix)
	if p == "" || !unicode.IsLetter(rune(p[0])) {
		p = "k" + p
	}
	maxPrefix := 15 - len(s)
	if maxPrefix < 1 {
		maxPrefix = 1
	}
	if len(p) > maxPrefix {
		p = p[:maxPrefix]
	}
	label := p + s
	if len(label) > 15 {
		label = label[:15]
	}
	return label
}

func NewOKENetwork(ctx *pulumi.Context, name string, args *OKENetworkArgs, opts ...pulumi.ResourceOption) (*OKENetwork, error) {
	component := &OKENetwork{}
	if err := ctx.RegisterComponentResource("oke:network:OKENetwork", name, component, opts...); err != nil {
		return nil, err
	}

	vcnCidr := args.VcnCidr
	if vcnCidr == "" {
		vcnCidr = "10.0.0.0/16"
	}
	clusterSubnetCidr := args.ClusterSubnetCidr
	if clusterSubnetCidr == "" {
		clusterSubnetCidr = "10.0.1.0/24"
	}
	nodeSubnetCidr := args.NodeSubnetCidr
	if nodeSubnetCidr == "" {
		nodeSubnetCidr = "10.0.2.0/24"
	}
	lbSubnetCidr := args.LbSubnetCidr
	if lbSubnetCidr == "" {
		lbSubnetCidr = "10.0.3.0/24"
	}

	childOpts := pulumi.Parent(component)

	vcn, err := core.NewVcn(ctx, fmt.Sprintf("%s-vcn", name), &core.VcnArgs{
		CompartmentId: args.CompartmentID,
		CidrBlocks:    pulumi.StringArray{pulumi.String(vcnCidr)},
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-vcn", name)),
		DnsLabel:      pulumi.String(sanitizeDNSLabel(name, "vcn")),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Vcn = vcn

	internetGateway, err := core.NewInternetGateway(ctx, fmt.Sprintf("%s-igw", name), &core.InternetGatewayArgs{
		CompartmentId: args.CompartmentID,
		VcnId:         vcn.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-igw", name)),
		Enabled:       pulumi.Bool(true),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.InternetGateway = internetGateway

	publicRouteTable, err := core.NewRouteTable(ctx, fmt.Sprintf("%s-public-rt", name), &core.RouteTableArgs{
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
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.PublicRouteTable = publicRouteTable

	natGateway, err := core.NewNatGateway(ctx, fmt.Sprintf("%s-nat-gw", name), &core.NatGatewayArgs{
		CompartmentId: args.CompartmentID,
		VcnId:         vcn.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-nat-gw", name)),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.NatGateway = natGateway

	privateRouteTable, err := core.NewRouteTable(ctx, fmt.Sprintf("%s-private-rt", name), &core.RouteTableArgs{
		CompartmentId: args.CompartmentID,
		VcnId:         vcn.ID(),
		DisplayName:   pulumi.String(fmt.Sprintf("oke-%s-private-rt", name)),
		RouteRules: core.RouteTableRouteRuleArray{
			&core.RouteTableRouteRuleArgs{
				Destination:     pulumi.String("0.0.0.0/0"),
				NetworkEntityId: natGateway.ID(),
				DestinationType: pulumi.String("CIDR_BLOCK"),
			},
		},
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.PrivateRouteTable = privateRouteTable

	// Security list for control plane + nodes.
	clusterSecurityList, err := core.NewSecurityList(ctx, fmt.Sprintf("%s-cluster-sl", name), &core.SecurityListArgs{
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
			// VCN internal traffic (node-to-node, control-plane-to-node)
			&core.SecurityListIngressSecurityRuleArgs{
				Protocol: pulumi.String("all"),
				Source:   pulumi.String(vcnCidr),
			},
			// ICMP Path MTU Discovery (required by OKE)
			&core.SecurityListIngressSecurityRuleArgs{
				Protocol: pulumi.String("1"), // ICMP
				Source:   pulumi.String("0.0.0.0/0"),
				IcmpOptions: &core.SecurityListIngressSecurityRuleIcmpOptionsArgs{
					Type: pulumi.Int(3),
					Code: pulumi.Int(4),
				},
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
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.ClusterSecurityList = clusterSecurityList

	// Subnet for cluster endpoint
	clusterSubnet, err := core.NewSubnet(ctx, fmt.Sprintf("%s-cluster-subnet", name), &core.SubnetArgs{
		CompartmentId:          args.CompartmentID,
		VcnId:                  vcn.ID(),
		CidrBlock:              pulumi.String(clusterSubnetCidr),
		DisplayName:            pulumi.String(fmt.Sprintf("oke-%s-cluster-subnet", name)),
		DnsLabel:               pulumi.String(sanitizeDNSLabel(name, "api")),
		RouteTableId:           publicRouteTable.ID(),
		SecurityListIds:        pulumi.StringArray{clusterSecurityList.ID()},
		ProhibitPublicIpOnVnic: pulumi.Bool(false),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.ClusterSubnet = clusterSubnet

	// Private subnet for worker nodes and pods (egress via NAT Gateway)
	nodeSubnet, err := core.NewSubnet(ctx, fmt.Sprintf("%s-node-subnet", name), &core.SubnetArgs{
		CompartmentId:          args.CompartmentID,
		VcnId:                  vcn.ID(),
		CidrBlock:              pulumi.String(nodeSubnetCidr),
		DisplayName:            pulumi.String(fmt.Sprintf("oke-%s-node-subnet", name)),
		DnsLabel:               pulumi.String(sanitizeDNSLabel(name, "nodes")),
		RouteTableId:           privateRouteTable.ID(),
		SecurityListIds:        pulumi.StringArray{clusterSecurityList.ID()},
		ProhibitPublicIpOnVnic: pulumi.Bool(true),
	}, childOpts, pulumi.DeleteBeforeReplace(true))
	if err != nil {
		return nil, err
	}
	component.NodeSubnet = nodeSubnet

	// Dedicated subnet for Service Load Balancers
	lbSubnet, err := core.NewSubnet(ctx, fmt.Sprintf("%s-lb-subnet", name), &core.SubnetArgs{
		CompartmentId:          args.CompartmentID,
		VcnId:                  vcn.ID(),
		CidrBlock:              pulumi.String(lbSubnetCidr),
		DisplayName:            pulumi.String(fmt.Sprintf("oke-%s-lb-subnet", name)),
		DnsLabel:               pulumi.String(sanitizeDNSLabel(name, "lb")),
		RouteTableId:           publicRouteTable.ID(),
		SecurityListIds:        pulumi.StringArray{clusterSecurityList.ID()},
		ProhibitPublicIpOnVnic: pulumi.Bool(false),
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.LbSubnet = lbSubnet

	if err := ctx.RegisterResourceOutputs(component, pulumi.Map{
		"vcnId":           vcn.ID(),
		"clusterSubnetId": clusterSubnet.ID(),
		"nodeSubnetId":    nodeSubnet.ID(),
		"lbSubnetId":      lbSubnet.ID(),
	}); err != nil {
		return nil, err
	}

	return component, nil
}
