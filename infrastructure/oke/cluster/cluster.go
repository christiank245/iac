package cluster

import (
	"encoding/base64"
	"fmt"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/containerengine"
	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/core"
	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/identity"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKEClusterArgs struct {
	CompartmentID     pulumi.StringInput
	KubernetesVersion pulumi.StringInput
	VcnID             pulumi.StringInput
	ClusterSubnetID   pulumi.StringInput
	NodeSubnetID      pulumi.StringInput
}

type OKECluster struct {
	pulumi.ResourceState

	Cluster         *containerengine.Cluster
	ClusterNodePool *containerengine.NodePool
}

func NewOkeCluster(ctx *pulumi.Context, name string, args *OKEClusterArgs, opts ...pulumi.ResourceOption) (*OKECluster, error) {
	nodeShape := pulumi.String("VM.Standard.A1.Flex")
	component := &OKECluster{}

	cluster, err := containerengine.NewCluster(ctx, "oke-cluster", &containerengine.ClusterArgs{
		CompartmentId:     args.CompartmentID,
		Name:              pulumi.String("oke-cluster"),
		VcnId:             args.VcnID,
		KubernetesVersion: args.KubernetesVersion,
		Type:              pulumi.String("BASIC_CLUSTER"),
		EndpointConfig: &containerengine.ClusterEndpointConfigArgs{
			SubnetId:          args.ClusterSubnetID,
			IsPublicIpEnabled: pulumi.Bool(true),
		},
		Options: &containerengine.ClusterOptionsArgs{
			ServiceLbSubnetIds: pulumi.StringArray{args.ClusterSubnetID},
			KubernetesNetworkConfig: &containerengine.ClusterOptionsKubernetesNetworkConfigArgs{
				PodsCidr:     pulumi.String("10.244.0.0/16"),
				ServicesCidr: pulumi.String("10.96.0.0/16"),
			},
		},
	})
	if err != nil {
		return nil, err
	}

	// ---------- Node Pool ----------
	// For a real setup, query availability domains and images.
	adsOutput := identity.GetAvailabilityDomainsOutput(ctx, identity.GetAvailabilityDomainsOutputArgs{
		CompartmentId: args.CompartmentID,
	})

	firstADName := adsOutput.ApplyT(func(res identity.GetAvailabilityDomainsResult) (string, error) {
		if len(res.AvailabilityDomains) == 0 {
			return "", fmt.Errorf("no availability domains found")
		}
		return res.AvailabilityDomains[0].Name, nil
	}).(pulumi.StringOutput)

	secondADName := adsOutput.ApplyT(func(res identity.GetAvailabilityDomainsResult) (string, error) {
		if len(res.AvailabilityDomains) == 0 {
			return "", fmt.Errorf("no availability domains found")
		}
		return res.AvailabilityDomains[1].Name, nil
	}).(pulumi.StringOutput)

	// You should look up the latest OKE image OCID for your region/shape.
	// Here we use a placeholder; replace with a real image OCID.
	imageIDSOutput := core.GetImagesOutput(ctx, core.GetImagesOutputArgs{
		CompartmentId:          args.CompartmentID,
		OperatingSystem:        pulumi.String("Oracle Linux"),
		OperatingSystemVersion: pulumi.String("9"),
		Shape:                  nodeShape,
		SortBy:                 pulumi.String("TIMECREATED"),
	})

	imageID := imageIDSOutput.ApplyT(func(res core.GetImagesResult) (string, error) {
		if len(res.Images) == 0 {
			return "", fmt.Errorf("no availability images found")
		}
		return res.Images[0].Id, nil
	}).(pulumi.StringOutput)

	placementConfigs := containerengine.NodePoolNodeConfigDetailsPlacementConfigArray{
		&containerengine.NodePoolNodeConfigDetailsPlacementConfigArgs{
			AvailabilityDomain: firstADName,
			SubnetId:           args.NodeSubnetID,
		},
		&containerengine.NodePoolNodeConfigDetailsPlacementConfigArgs{
			AvailabilityDomain: secondADName,
			SubnetId:           args.NodeSubnetID,
		},
	}

	cloudInitScript := `#cloud-config
bootcmd:
  - |
    set -e
    # Grow partition 1 on the boot disk (commonly /dev/sda)
    if command -v growpart >/dev/null 2>&1; then
      growpart /dev/sda 1 || true
    fi
    # Resize filesystem (ext4 or xfs)
    if findmnt -n -o FSTYPE / | grep -q ext4; then
      resize2fs /dev/sda1 || true
    elif findmnt -n -o FSTYPE / | grep -q xfs; then
      xfs_growfs / || true
    fi
`

	base64CloudInit := base64.StdEncoding.EncodeToString([]byte(cloudInitScript))

	nodePool, err := containerengine.NewNodePool(ctx, "oke-node-pool", &containerengine.NodePoolArgs{
		ClusterId:         cluster.ID(),
		CompartmentId:     args.CompartmentID,
		Name:              pulumi.String("oke-node-pool"),
		KubernetesVersion: args.KubernetesVersion,
		NodeShape:         nodeShape,
		NodeMetadata: pulumi.StringMap{
			"user_data": pulumi.String(base64CloudInit),
		},
		NodeShapeConfig: &containerengine.NodePoolNodeShapeConfigArgs{
			MemoryInGbs: pulumi.Float64(12),
			Ocpus:       pulumi.Float64(2),
		},
		NodeSourceDetails: &containerengine.NodePoolNodeSourceDetailsArgs{
			ImageId:             imageID,
			SourceType:          pulumi.String("IMAGE"),
			BootVolumeSizeInGbs: pulumi.String("100"),
		},
		NodeConfigDetails: &containerengine.NodePoolNodeConfigDetailsArgs{
			Size:             pulumi.Int(2),
			PlacementConfigs: placementConfigs,
		},
		InitialNodeLabels: containerengine.NodePoolInitialNodeLabelArray{
			&containerengine.NodePoolInitialNodeLabelArgs{
				Key:   pulumi.String("node-pool"),
				Value: pulumi.String(name),
			},
		},
	})
	if err != nil {
		return nil, err
	}

	// ---------- Exports ----------
	ctx.Export("clusterId", cluster.ID())
	ctx.Export("nodePoolId", nodePool.ID())

	component.Cluster = cluster
	return component, nil
}
