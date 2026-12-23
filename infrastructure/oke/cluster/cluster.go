package cluster

import (
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/containerengine"
	"github.com/pulumi/pulumi-oci/sdk/v4/go/oci/identity"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

type OKEClusterArgs struct {
	CompartmentID          pulumi.StringInput
	KubernetesVersion      pulumi.StringInput
	VcnID                  pulumi.StringInput
	ClusterSubnetID        pulumi.StringInput
	NodeSubnetID           pulumi.StringInput
	LbSubnetID             pulumi.StringInput
	ClusterType            string
	PodsCidr               string
	ServicesCidr           string
	NodeShape              string
	NodeCount              int
	NodeOcpus              float64
	NodeMemoryInGbs        float64
	BootVolumeSizeInGbs    string
	OperatingSystem        string
	OperatingSystemVersion string
}

type OKECluster struct {
	pulumi.ResourceState

	Cluster         *containerengine.Cluster
	ClusterNodePool *containerengine.NodePool
	KubeConfig      pulumi.StringOutput
}

func NewOkeCluster(ctx *pulumi.Context, name string, args *OKEClusterArgs, opts ...pulumi.ResourceOption) (*OKECluster, error) {
	component := &OKECluster{}
	if err := ctx.RegisterComponentResource("oke:cluster:OKECluster", name, component, opts...); err != nil {
		return nil, err
	}

	clusterType := args.ClusterType
	if clusterType == "" {
		clusterType = "BASIC_CLUSTER"
	}
	podsCidr := args.PodsCidr
	if podsCidr == "" {
		podsCidr = "10.244.0.0/16"
	}
	servicesCidr := args.ServicesCidr
	if servicesCidr == "" {
		servicesCidr = "10.96.0.0/16"
	}
	nodeShape := args.NodeShape
	if nodeShape == "" {
		nodeShape = "VM.Standard.A1.Flex"
	}
	nodeCount := args.NodeCount
	if nodeCount <= 0 {
		nodeCount = 2
	}
	nodeOcpus := args.NodeOcpus
	if nodeOcpus <= 0 {
		nodeOcpus = 2
	}
	nodeMemoryInGbs := args.NodeMemoryInGbs
	if nodeMemoryInGbs <= 0 {
		nodeMemoryInGbs = 12
	}
	bootVolumeSize := args.BootVolumeSizeInGbs
	if bootVolumeSize == "" {
		bootVolumeSize = "100"
	}
	osName := args.OperatingSystem
	if osName == "" {
		osName = "Oracle Linux"
	}
	osVersion := args.OperatingSystemVersion
	if osVersion == "" {
		osVersion = "9"
	}
	lbSubnetID := args.LbSubnetID
	if lbSubnetID == nil {
		lbSubnetID = args.ClusterSubnetID
	}

	childOpts := pulumi.Parent(component)

	allNodePoolOptions := containerengine.GetNodePoolOptionOutput(ctx, containerengine.GetNodePoolOptionOutputArgs{
		CompartmentId:    args.CompartmentID.ToStringOutput(),
		NodePoolOptionId: pulumi.String("all"),
	}, pulumi.Parent(component))

	resolvedK8sVersion := pulumi.All(allNodePoolOptions, args.KubernetesVersion.ToStringOutput()).ApplyT(func(all []any) (string, error) {
		opts := all[0].(containerengine.GetNodePoolOptionResult)
		requested := all[1].(string)
		if !strings.HasPrefix(requested, "v") {
			requested = "v" + requested
		}
		for _, v := range opts.KubernetesVersions {
			if v == requested {
				return v, nil
			}
		}
		var latestMatch string
		prefix := requested + "."
		for _, v := range opts.KubernetesVersions {
			if strings.HasPrefix(v, prefix) {
				latestMatch = v
			}
		}
		if latestMatch != "" {
			return latestMatch, nil
		}
		return requested, nil
	}).(pulumi.StringOutput)

	cluster, err := containerengine.NewCluster(ctx, fmt.Sprintf("%s-cluster", name), &containerengine.ClusterArgs{
		CompartmentId:     args.CompartmentID,
		Name:              pulumi.String(fmt.Sprintf("oke-%s-cluster", name)),
		VcnId:             args.VcnID,
		KubernetesVersion: resolvedK8sVersion,
		Type:              pulumi.String(clusterType),
		ClusterPodNetworkOptions: containerengine.ClusterClusterPodNetworkOptionArray{
			&containerengine.ClusterClusterPodNetworkOptionArgs{
				CniType: pulumi.String("OCI_VCN_IP_NATIVE"),
			},
		},
		EndpointConfig: &containerengine.ClusterEndpointConfigArgs{
			SubnetId:          args.ClusterSubnetID,
			IsPublicIpEnabled: pulumi.Bool(true),
		},
		Options: &containerengine.ClusterOptionsArgs{
			ServiceLbSubnetIds: pulumi.StringArray{lbSubnetID},
			KubernetesNetworkConfig: &containerengine.ClusterOptionsKubernetesNetworkConfigArgs{
				PodsCidr:     pulumi.String(podsCidr),
				ServicesCidr: pulumi.String(servicesCidr),
			},
		},
	}, childOpts)
	if err != nil {
		return nil, err
	}
	component.Cluster = cluster

	// ---------- Node Pool ----------
	adsOutput := identity.GetAvailabilityDomainsOutput(ctx, identity.GetAvailabilityDomainsOutputArgs{
		CompartmentId: args.CompartmentID,
	}, pulumi.Parent(component))

	placementConfigs := pulumi.All(adsOutput, args.NodeSubnetID.ToStringOutput()).ApplyT(func(all []any) ([]containerengine.NodePoolNodeConfigDetailsPlacementConfig, error) {
		ads := all[0].(identity.GetAvailabilityDomainsResult)
		subnetID := all[1].(string)
		if len(ads.AvailabilityDomains) == 0 {
			return nil, fmt.Errorf("no availability domains found")
		}
		configs := make([]containerengine.NodePoolNodeConfigDetailsPlacementConfig, len(ads.AvailabilityDomains))
		for i, ad := range ads.AvailabilityDomains {
			configs[i] = containerengine.NodePoolNodeConfigDetailsPlacementConfig{
				AvailabilityDomain: ad.Name,
				SubnetId:           subnetID,
			}
		}
		return configs, nil
	}).(containerengine.NodePoolNodeConfigDetailsPlacementConfigArrayOutput)

	osArch := "X86_64"
	if strings.Contains(nodeShape, ".A1.") || strings.Contains(nodeShape, ".A2.") || strings.Contains(nodeShape, ".A4.") {
		osArch = "AARCH64"
	}

	nodePoolOptionsOutput := containerengine.GetNodePoolOptionOutput(ctx, containerengine.GetNodePoolOptionOutputArgs{
		CompartmentId:    args.CompartmentID.ToStringOutput(),
		NodePoolOptionId: cluster.ID(),
	}, pulumi.Parent(component))

	imageID := pulumi.All(nodePoolOptionsOutput, resolvedK8sVersion).ApplyT(func(all []any) (string, error) {
		opts := all[0].(containerengine.GetNodePoolOptionResult)
		k8sVer := strings.TrimPrefix(all[1].(string), "v")

		osTokens := strings.Fields(osName)
		osPrefix := strings.Join(osTokens, "-") + "-" + osVersion // e.g. "Oracle-Linux-9"

		var fallbackID string
		for _, src := range opts.Sources {
			if src.SourceType != "IMAGE" {
				continue
			}
			// OKE sourceName format:
			// - AARCH64: Oracle-Linux-9.x-aarch64-YYYY.MM.DD-0-OKE-1.xx.x-...
			// - X86_64:  Oracle-Linux-9.x-YYYY.MM.DD-0-OKE-1.xx.x-... (no GPU)
			if strings.Contains(src.SourceName, "-Gen2-GPU-") {
				continue
			}
			if osArch == "AARCH64" && !strings.Contains(src.SourceName, "-aarch64-") {
				continue
			}
			if osArch == "X86_64" && strings.Contains(src.SourceName, "-aarch64-") {
				continue
			}
			if !strings.HasPrefix(src.SourceName, osPrefix+".") && !strings.HasPrefix(src.SourceName, osPrefix+"-") {
				continue
			}
			if fallbackID == "" {
				fallbackID = src.ImageId
			}
			if strings.Contains(src.SourceName, "-OKE-"+k8sVer) {
				return src.ImageId, nil
			}
		}
		if fallbackID != "" {
			return fallbackID, nil
		}
		return "", fmt.Errorf("no OKE worker image found for %s %s (%s, k8s %s)", osName, osVersion, osArch, k8sVer)
	}).(pulumi.StringOutput)

	cloudInitScript := `#cloud-config
bootcmd:
  - |
    set -e
    # Grow partition on the boot disk
    /usr/libexec/oci-growfs -y || true
runcmd:
  - |
    set -e
    curl --fail -H "Authorization: Bearer Oracle" -L0 http://169.254.169.254/opc/v2/instance/metadata/oke_init_script | base64 --decode >/var/run/oke-init.sh
    bash /var/run/oke-init.sh
    dnf install -y iscsi-initiator-utils nfs-utils
    systemctl enable --now iscsid
`

	base64CloudInit := base64.StdEncoding.EncodeToString([]byte(cloudInitScript))

	nodePool, err := containerengine.NewNodePool(ctx, fmt.Sprintf("%s-node-pool", name), &containerengine.NodePoolArgs{
		ClusterId:         cluster.ID(),
		CompartmentId:     args.CompartmentID,
		Name:              pulumi.String(fmt.Sprintf("oke-%s-node-pool", name)),
		KubernetesVersion: resolvedK8sVersion,
		NodeShape:         pulumi.String(nodeShape),
		NodeMetadata: pulumi.StringMap{
			"user_data": pulumi.String(base64CloudInit),
		},
		NodeShapeConfig: &containerengine.NodePoolNodeShapeConfigArgs{
			MemoryInGbs: pulumi.Float64(nodeMemoryInGbs),
			Ocpus:       pulumi.Float64(nodeOcpus),
		},
		NodeSourceDetails: &containerengine.NodePoolNodeSourceDetailsArgs{
			ImageId:             imageID,
			SourceType:          pulumi.String("IMAGE"),
			BootVolumeSizeInGbs: pulumi.String(bootVolumeSize),
		},
		NodeConfigDetails: &containerengine.NodePoolNodeConfigDetailsArgs{
			Size:             pulumi.Int(nodeCount),
			PlacementConfigs: placementConfigs,
			NodePoolPodNetworkOptionDetails: &containerengine.NodePoolNodeConfigDetailsNodePoolPodNetworkOptionDetailsArgs{
				CniType:        pulumi.String("OCI_VCN_IP_NATIVE"),
				MaxPodsPerNode: pulumi.Int(31),
				PodSubnetIds:   pulumi.StringArray{args.NodeSubnetID},
			},
		},
		InitialNodeLabels: containerengine.NodePoolInitialNodeLabelArray{
			&containerengine.NodePoolInitialNodeLabelArgs{
				Key:   pulumi.String("node-pool"),
				Value: pulumi.String(name),
			},
		},
	}, childOpts, pulumi.DeleteBeforeReplace(true), pulumi.ReplaceOnChanges([]string{"nodeConfigDetails"}))
	if err != nil {
		return nil, err
	}
	component.ClusterNodePool = nodePool

	kubeConfig := containerengine.GetClusterKubeConfigOutput(ctx, containerengine.GetClusterKubeConfigOutputArgs{
		ClusterId:    cluster.ID(),
		Endpoint:     pulumi.String("PUBLIC_ENDPOINT"),
		TokenVersion: pulumi.String("2.0.0"),
	}, pulumi.Parent(component)).Content()
	component.KubeConfig = pulumi.ToSecret(kubeConfig).(pulumi.StringOutput)

	if err := ctx.RegisterResourceOutputs(component, pulumi.Map{
		"clusterId":  cluster.ID(),
		"nodePoolId": nodePool.ID(),
		"kubeconfig": component.KubeConfig,
	}); err != nil {
		return nil, err
	}

	return component, nil
}
