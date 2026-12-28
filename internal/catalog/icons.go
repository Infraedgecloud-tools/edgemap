package catalog

import "strings"

const (
	network  = "Networking%20&%20Content%20Delivery/"
	security = "Security,%20Identity,%20&%20Compliance/"
	manage   = "Management%20&%20Governance/"
	groups   = "_Group%20Icons/"
	iam      = security + "AWS-Identity-and-Access-Management-IAM_"

	iconIAM      = security + "AWS-Identify-and-Access-Management_IAM.svg" // the icon host's own spelling
	iconRole     = iam + "Role_light-bg.svg"
	iconPolicy   = iam + "Permissions_light-bg.svg"
	iconLambda   = "Compute/AWS-Lambda.svg"
	iconS3       = "Storage/Amazon-Simple-Storage-Service-S3.svg"
	iconELB      = network + "Elastic-Load-Balancing.svg"
	iconEC2      = "Compute/Amazon-EC2.svg"
	iconScaling  = "Compute/Amazon-EC2-Auto-Scaling.svg"
	iconSNS      = "Application%20Integration/Amazon-Simple-Notification-Service-SNS.svg"
	iconSQS      = "Application%20Integration/Amazon-Simple-Queue-Service-SQS.svg"
	iconECR      = "Compute/Amazon-EC2-Container-Registry.svg"
	iconEFS      = "Storage/Amazon-Elastic-File-System_EFS.svg"
	iconRDS      = "Database/Amazon-RDS.svg"
	iconAurora   = "Database/Amazon-Aurora.svg"
	iconDynamo   = "Database/Amazon-DynamoDB.svg"
	iconRoutes   = network + "Amazon-Route-53_Route-Table_light-bg.svg"
	iconVPC      = network + "Amazon-VPC.svg"
	iconFirewall = "_General/Generic_Firewall.svg"
	iconSSO      = security + "AWS-Single-Sign-On.svg"
	iconKMS      = security + "AWS-Key-Management-Service.svg"
	iconSecrets  = security + "AWS-Secrets-Manager.svg"
	iconCert     = security + "AWS-Certificate-Manager.svg"
	iconCDN      = network + "Amazon-CloudFront.svg"
	iconSteps    = "Application%20Integration/AWS-Step-Functions.svg"
	iconMSK      = "Analytics/Amazon-Managed-Streaming-for-Kafka.svg"
	iconSearch   = "Analytics/Amazon-Elasticsearch-Service.svg"
	iconRedshift = "Analytics/Amazon-Redshift.svg"
	iconSSM      = manage + "AWS-Systems-Manager.svg"
	iconBackup   = "Storage/AWS-Backup.svg"
)

// families gives an icon to every resource type of a service that has no icon
// of its own in AWS. The longest matching prefix wins.
var families = map[string]string{
	"aws_iam_":                         iconIAM,
	"aws_iam_role":                     iconRole,
	"aws_iam_instance_profile":         iconRole,
	"aws_iam_policy":                   iconPolicy,
	"aws_iam_role_policy":              iconPolicy,
	"aws_iam_user_policy":              iconPolicy,
	"aws_iam_group_policy":             iconPolicy,
	"aws_accessanalyzer_":              iam + "Access-Analyzer_light-bg.svg",
	"aws_identitystore_":               iconSSO,
	"aws_ssoadmin_":                    iconSSO,
	"aws_security_group":               iconFirewall,
	"aws_default_security_group":       iconFirewall,
	"aws_vpc_security_group_":          iconFirewall,
	"aws_networkfirewall_":             iconFirewall,
	"aws_network_acl":                  network + "Amazon-VPC_Network-Access-Control-List_light-bg.svg",
	"aws_default_network_acl":          network + "Amazon-VPC_Network-Access-Control-List_light-bg.svg",
	"aws_vpc":                          iconVPC,
	"aws_default_vpc":                  iconVPC,
	"aws_vpc_peering_":                 network + "Amazon-VPC_Peering_light-bg.svg",
	"aws_vpn_":                         network + "Amazon-VPC_VPN-Gateway_light-bg.svg",
	"aws_vpn_connection":               network + "Amazon-VPC_VPN-Connection_light-bg.svg",
	"aws_customer_gateway":             network + "Amazon-VPC_Customer-Gateway_light-bg.svg",
	"aws_egress_only_internet_gateway": network + "Amazon-VPC_Internet-Gateway_light-bg.svg",
	"aws_flow_log":                     network + "Amazon-VPC_Flow-Logs_light-bg.svg",
	"aws_network_interface":            network + "Amazon-VPC_Elastic-Network-Interface_light-bg.svg",
	"aws_route":                        iconRoutes,
	"aws_default_route_table":          iconRoutes,
	"aws_route53_":                     iconDNS,
	"aws_ec2_transit_gateway":          network + "AWS-Transit-Gateway.svg",
	"aws_dx_":                          network + "AWS-Direct-Connect.svg",
	"aws_globalaccelerator_":           network + "AWS-Global-Accelerator.svg",
	"aws_appmesh_":                     network + "AWS-App-Mesh.svg",
	"aws_service_discovery_":           iconCloudMap,
	"aws_cloudfront_":                  iconCDN,
	"aws_api_gateway_":                 iconAPI,
	"aws_apigatewayv2_":                iconAPI,
	"aws_lb":                           iconELB,
	"aws_alb":                          iconELB,
	"aws_elb":                          iconELB,
	"aws_eip":                          "Compute/Amazon-EC2_Elastic-IP-Address_light-bg.svg",
	"aws_ami":                          "Compute/Amazon-EC2_AMI_light-bg.svg",
	"aws_launch_":                      iconEC2,
	"aws_key_pair":                     iconEC2,
	"aws_spot_":                        iconEC2,
	"aws_ec2_":                         iconEC2,
	"aws_autoscaling_":                 iconScaling,
	"aws_appautoscaling_":              "Compute/Amazon-Application-Auto-Scaling.svg",
	"aws_lambda_":                      iconLambda,
	"aws_ecs_":                         iconECS,
	"aws_ecs_task_definition":          "Compute/Amazon-Elastic-Container-Service_Task_light-bg.svg",
	"aws_ecr":                          iconECR,
	"aws_eks_":                         iconEKS,
	"aws_batch_":                       "Compute/AWS-Batch.svg",
	"aws_elastic_beanstalk_":           "Compute/AWS-Elastic-Beanstalk.svg",
	"aws_lightsail_":                   "Compute/Amazon-Lightsail.svg",
	"aws_s3":                           iconS3,
	"aws_glacier_":                     "Storage/Amazon-S3-Glacier.svg",
	"aws_efs_":                         iconEFS,
	"aws_fsx_":                         "Storage/Amazon-FSx.svg",
	"aws_ebs_":                         "Storage/Amazon-Elastic-Block-Store-EBS.svg",
	"aws_backup_":                      iconBackup,
	"aws_transfer_":                    "Migration%20&%20Transfer/AWS-Transfer-Family.svg",
	"aws_datasync_":                    "Migration%20&%20Transfer/AWS-DataSync.svg",
	"aws_dms_":                         "Migration%20&%20Transfer/AWS-Database-Migration-Service.svg",
	"aws_db_":                          iconRDS,
	"aws_rds_":                         iconRDS,
	"aws_dynamodb_":                    iconDynamo,
	"aws_dax_":                         iconDynamo,
	"aws_elasticache_":                 iconCache,
	"aws_docdb_":                       "Database/Amazon-DocumentDB-MongoDB.svg",
	"aws_neptune_":                     "Database/Amazon-Neptune.svg",
	"aws_timestream":                   "Database/Amazon-Timestream.svg",
	"aws_redshift":                     iconRedshift,
	"aws_sqs_":                         iconSQS,
	"aws_sns_":                         iconSNS,
	"aws_mq_":                          "Application%20Integration/Amazon-MQ.svg",
	"aws_appsync_":                     "Application%20Integration/Amazon-AppSync.svg",
	"aws_sfn_":                         iconSteps,
	"aws_cloudwatch_":                  iconWatch,
	"aws_cloudwatch_event_":            iconEvents,
	"aws_cloudwatch_metric_alarm":      manage + "Amazon-CloudWatch_Alarm_light-bg.svg",
	"aws_scheduler_":                   iconEvents,
	"aws_pipes_":                       iconEvents,
	"aws_ses":                          "Customer%20Engagement/Amazon-Simple-Email-Service-SES.svg",
	"aws_kinesis_":                     iconKinesis,
	"aws_msk":                          iconMSK,
	"aws_opensearch":                   iconSearch,
	"aws_elasticsearch_":               iconSearch,
	"aws_glue_":                        "Analytics/AWS-Glue.svg",
	"aws_athena_":                      "Analytics/Amazon-Athena.svg",
	"aws_emr":                          "Analytics/Amazon-EMR.svg",
	"aws_lakeformation_":               "Analytics/AWS-Lake-Formation.svg",
	"aws_sagemaker_":                   "Machine%20Learning/Amazon-SageMaker.svg",
	"aws_kms_":                         iconKMS,
	"aws_secretsmanager_":              iconSecrets,
	"aws_acm":                          iconCert,
	"aws_waf":                          security + "AWS-WAF.svg",
	"aws_shield_":                      security + "AWS-Shield.svg",
	"aws_cognito_":                     security + "Amazon-Cognito.svg",
	"aws_guardduty_":                   security + "Amazon-GuardDuty.svg",
	"aws_securityhub_":                 security + "AWS-Security-Hub.svg",
	"aws_inspector":                    security + "Amazon-Inspector.svg",
	"aws_macie":                        security + "Amazon-Macie.svg",
	"aws_ram_":                         security + "AWS-Resource-Access-Manager.svg",
	"aws_directory_service_":           security + "AWS-Directory-Service.svg",
	"aws_config_":                      manage + "AWS-Config.svg",
	"aws_ssm_":                         iconSSM,
	"aws_organizations_":               manage + "AWS-Organizations.svg",
	"aws_cloudformation_":              manage + "AWS-CloudFormation.svg",
	"aws_controltower_":                manage + "AWS-Control-Tower.svg",
	"aws_codebuild_":                   "Developer%20Tools/AWS-CodeBuild.svg",
	"aws_codepipeline":                 "Developer%20Tools/AWS-CodePipeline.svg",
	"aws_codedeploy_":                  "Developer%20Tools/AWS-CodeDeploy.svg",
	"aws_codecommit_":                  "Developer%20Tools/AWS-CodeCommit.svg",
	"aws_codestar":                     "Developer%20Tools/AWS-CodeStar.svg",
	"aws_xray_":                        "Developer%20Tools/AWS-X-Ray.svg",
	"aws_amplify_":                     "Mobile/AWS-Amplify.svg",
	"aws_budgets_":                     "AWS%20Cost%20Management/AWS-Budgets.svg",
}

// modules maps the names of public registry modules to what they mainly create.
var modules = map[string]string{
	"acm":               iconCert,
	"alb":               iconELB,
	"apigateway-v2":     iconAPI,
	"atlantis":          iconECS,
	"autoscaling":       iconScaling,
	"cloudfront":        iconCDN,
	"cloudwatch":        iconWatch,
	"dynamodb-table":    iconDynamo,
	"ec2-instance":      iconEC2,
	"ecr":               iconECR,
	"ecs":               iconECS,
	"efs":               iconEFS,
	"eks":               iconEKS,
	"elasticache":       iconCache,
	"elb":               iconELB,
	"eventbridge":       iconEvents,
	"iam":               iconIAM,
	"key-pair":          iconEC2,
	"kms":               iconKMS,
	"lambda":            iconLambda,
	"msk-kafka-cluster": iconMSK,
	"nlb":               iconELB,
	"opensearch":        iconSearch,
	"rds":               iconRDS,
	"rds-aurora":        iconAurora,
	"redshift":          iconRedshift,
	"route53":           iconDNS,
	"s3-bucket":         iconS3,
	"secrets-manager":   iconSecrets,
	"security-group":    iconFirewall,
	"sns":               iconSNS,
	"sqs":               iconSQS,
	"ssm-parameter":     iconSSM,
	"step-functions":    iconSteps,
	"transit-gateway":   network + "AWS-Transit-Gateway.svg",
	"vpc":               iconVPC,
	"wafv2":             security + "AWS-WAF.svg",
}

// containers holds the icons of drawn containers, by node type or subnet tier.
var containers = map[string]string{
	"region":          groups + "Region_light-bg.svg",
	"global":          groups + "AWS-Cloud_light-bg.svg",
	"aws_vpc":         iconVPC,
	"aws_default_vpc": iconVPC,
	"aws_vpc_module":  iconVPC,
	"public":          groups + "VPC-subnet-public_light-bg.svg",
	"private":         groups + "VPC-subnet-private_light-bg.svg",
}

// Icon returns the icon path of a resource type, or "" when none fits.
func Icon(kind string) string {
	if icon := AWS[kind].Icon; icon != "" {
		return icon
	}
	// Prefixes end at any character, so the longest one is found by shortening.
	for end := len(kind); end > len("aws_"); end-- {
		if icon := families[kind[:end]]; icon != "" {
			return icon
		}
	}
	return ""
}

// ContainerIcon returns the icon path of a container type or subnet tier.
func ContainerIcon(kind string) string { return containers[kind] }

// ModuleIcon returns the icon path for a module's source. Only published modules
// are recognised by name: a local directory can be called anything.
func ModuleIcon(source string) string {
	source, _, _ = strings.Cut(source, " @ ")
	source, _, _ = strings.Cut(source, "?")
	parts := strings.Split(source, "/")
	for i, part := range parts {
		if name, ok := strings.CutPrefix(part, "terraform-aws-"); ok && name != "modules" {
			return modules[strings.TrimSuffix(name, ".git")]
		}
		if i > 1 && part == "aws" && !strings.HasPrefix(source, ".") {
			return modules[parts[i-1]]
		}
	}
	return ""
}
