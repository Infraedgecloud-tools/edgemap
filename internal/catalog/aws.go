// Package catalog describes AWS display and containment semantics.
package catalog

import "strings"

// Resource describes an AWS resource independently of dependency edges.
type Resource struct {
	Service          string
	Global           bool
	ParentAttributes []string
	Icon             string
}

var AWS = map[string]Resource{
	"aws_vpc":                                     {Service: "VPC"},
	"aws_subnet":                                  {Service: "Subnet", ParentAttributes: []string{"vpc_id"}},
	"aws_instance":                                {Service: "EC2", ParentAttributes: []string{"subnet_id"}, Icon: "Compute/Amazon-EC2.svg"},
	"aws_lb":                                      {Service: "Load balancer", ParentAttributes: []string{"subnets", "subnet_id"}, Icon: "Networking%20&%20Content%20Delivery/Elastic-Load-Balancing.svg"},
	"aws_alb":                                     {Service: "Load balancer", ParentAttributes: []string{"subnets", "subnet_id"}, Icon: "Networking%20&%20Content%20Delivery/Elastic-Load-Balancing.svg"},
	"aws_autoscaling_group":                       {Service: "Auto Scaling", ParentAttributes: []string{"vpc_zone_identifier"}, Icon: "Compute/Amazon-EC2-Auto-Scaling.svg"},
	"aws_db_subnet_group":                         {Service: "DB subnet group", ParentAttributes: []string{"subnet_ids"}},
	"aws_db_instance":                             {Service: "RDS", ParentAttributes: []string{"db_subnet_group_name"}, Icon: "Database/Amazon-RDS.svg"},
	"aws_rds_cluster":                             {Service: "Aurora", ParentAttributes: []string{"db_subnet_group_name"}, Icon: "Database/Amazon-Aurora.svg"},
	"aws_rds_cluster_instance":                    {Service: "Aurora instance", ParentAttributes: []string{"cluster_identifier", "db_subnet_group_name"}, Icon: "Database/Amazon-Aurora.svg"},
	"aws_lambda_function":                         {Service: "Lambda", ParentAttributes: []string{"subnet_ids"}, Icon: "Compute/AWS-Lambda.svg"},
	"aws_security_group":                          {Service: "Security group", ParentAttributes: []string{"vpc_id"}},
	"aws_security_group_rule":                     {Service: "Security rule", ParentAttributes: []string{"security_group_id"}},
	"aws_vpc_security_group_ingress_rule":         {Service: "Ingress rule", ParentAttributes: []string{"security_group_id"}},
	"aws_vpc_security_group_egress_rule":          {Service: "Egress rule", ParentAttributes: []string{"security_group_id"}},
	"aws_internet_gateway":                        {Service: "Internet gateway", ParentAttributes: []string{"vpc_id"}, Icon: "Networking%20&%20Content%20Delivery/Amazon-VPC_Internet-Gateway_light-bg.svg"},
	"aws_nat_gateway":                             {Service: "NAT gateway", ParentAttributes: []string{"subnet_id"}, Icon: "Networking%20&%20Content%20Delivery/Amazon-VPC_NAT-Gateway_light-bg.svg"},
	"aws_route_table":                             {Service: "Route table", ParentAttributes: []string{"vpc_id"}},
	"aws_route_table_association":                 {Service: "Route association", ParentAttributes: []string{"subnet_id"}},
	"aws_route":                                   {Service: "Route", ParentAttributes: []string{"route_table_id"}},
	"aws_vpc_endpoint":                            {Service: "VPC endpoint", Icon: iconEndpoint},
	"aws_elasticache_subnet_group":                {Service: "Cache subnet group", ParentAttributes: []string{"subnet_ids"}},
	"aws_elasticache_cluster":                     {Service: "ElastiCache", ParentAttributes: []string{"subnet_group_name"}, Icon: iconCache},
	"aws_efs_mount_target":                        {Service: "EFS mount", ParentAttributes: []string{"subnet_id"}},
	"aws_s3_bucket":                               {Service: "S3", Global: true, Icon: "Storage/Amazon-Simple-Storage-Service-S3.svg"},
	"aws_ecs_cluster":                             {Service: "ECS cluster", Icon: iconECS},
	"aws_ecs_service":                             {Service: "ECS service", Icon: iconECS},
	"aws_eks_cluster":                             {Service: "EKS cluster", Icon: iconEKS},
	"aws_eks_node_group":                          {Service: "EKS node group", Icon: iconEKS},
	"aws_eks_fargate_profile":                     {Service: "EKS Fargate profile", Icon: "Compute/AWS-Fargate.svg"},
	"aws_ecr_repository":                          {Service: "ECR"},
	"aws_batch_compute_environment":               {Service: "Batch", Icon: "Compute/AWS-Batch.svg"},
	"aws_batch_job_queue":                         {Service: "Batch queue", Icon: "Compute/AWS-Batch.svg"},
	"aws_lb_target_group":                         {Service: "Target group"},
	"aws_alb_target_group":                        {Service: "Target group"},
	"aws_dynamodb_table":                          {Service: "DynamoDB", Icon: "Database/Amazon-DynamoDB.svg"},
	"aws_elasticache_replication_group":           {Service: "ElastiCache", ParentAttributes: []string{"subnet_group_name"}, Icon: iconCache},
	"aws_elasticache_serverless_cache":            {Service: "ElastiCache", Icon: iconCache},
	"aws_redshift_cluster":                        {Service: "Redshift", ParentAttributes: []string{"cluster_subnet_group_name"}, Icon: "Analytics/Amazon-Redshift.svg"},
	"aws_db_proxy":                                {Service: "RDS Proxy", Icon: "Database/Amazon-RDS.svg"},
	"aws_sqs_queue":                               {Service: "SQS", Icon: "Application%20Integration/Amazon-Simple-Queue-Service-SQS.svg"},
	"aws_sns_topic":                               {Service: "SNS", Icon: "Application%20Integration/Amazon-Simple-Notification-Service-SNS.svg"},
	"aws_cloudwatch_event_rule":                   {Service: "EventBridge rule", Icon: iconEvents},
	"aws_cloudwatch_event_bus":                    {Service: "EventBridge bus", Icon: iconEvents},
	"aws_scheduler_schedule":                      {Service: "EventBridge schedule", Icon: iconEvents},
	"aws_sfn_state_machine":                       {Service: "Step Functions", Icon: "Application%20Integration/AWS-Step-Functions.svg"},
	"aws_api_gateway_rest_api":                    {Service: "API Gateway", Icon: iconAPI},
	"aws_apigatewayv2_api":                        {Service: "API Gateway", Icon: iconAPI},
	"aws_api_gateway_domain_name":                 {Service: "API Gateway domain", Icon: iconAPI},
	"aws_apigatewayv2_domain_name":                {Service: "API Gateway domain", Icon: iconAPI},
	"aws_cloudfront_distribution":                 {Service: "CloudFront", Global: true, Icon: "Networking%20&%20Content%20Delivery/Amazon-CloudFront.svg"},
	"aws_route53_zone":                            {Service: "Route 53 zone", Global: true, Icon: iconDNS},
	"aws_route53_record":                          {Service: "Route 53 record", Global: true, Icon: iconDNS},
	"aws_ec2_transit_gateway":                     {Service: "Transit gateway", Icon: "Networking%20&%20Content%20Delivery/AWS-Transit-Gateway.svg"},
	"aws_vpn_gateway":                             {Service: "VPN gateway"},
	"aws_customer_gateway":                        {Service: "Customer gateway"},
	"aws_vpn_connection":                          {Service: "VPN connection"},
	"aws_vpc_peering_connection":                  {Service: "VPC peering"},
	"aws_vpc_endpoint_service":                    {Service: "VPC endpoint service", Icon: iconEndpoint},
	"aws_service_discovery_private_dns_namespace": {Service: "Cloud Map", ParentAttributes: []string{"vpc"}, Icon: iconCloudMap},
	"aws_service_discovery_http_namespace":        {Service: "Cloud Map", Icon: iconCloudMap},
	"aws_service_discovery_service":               {Service: "Cloud Map service", Icon: iconCloudMap},
	"aws_kms_key":                                 {Service: "KMS key", Icon: "Security,%20Identity,%20&%20Compliance/AWS-Key-Management-Service.svg"},
	"aws_secretsmanager_secret":                   {Service: "Secret", Icon: "Security,%20Identity,%20&%20Compliance/AWS-Secrets-Manager.svg"},
	"aws_acm_certificate":                         {Service: "Certificate", Icon: "Security,%20Identity,%20&%20Compliance/AWS-Certificate-Manager.svg"},
	"aws_wafv2_web_acl":                           {Service: "WAF", Icon: "Security,%20Identity,%20&%20Compliance/AWS-WAF.svg"},
	"aws_cognito_user_pool":                       {Service: "Cognito", Icon: "Security,%20Identity,%20&%20Compliance/Amazon-Cognito.svg"},
	"aws_guardduty_detector":                      {Service: "GuardDuty", Icon: "Security,%20Identity,%20&%20Compliance/Amazon-GuardDuty.svg"},
	"aws_securityhub_account":                     {Service: "Security Hub", Icon: "Security,%20Identity,%20&%20Compliance/AWS-Security-Hub.svg"},
	"aws_config_configuration_recorder":           {Service: "Config", Icon: "Management%20&%20Governance/AWS-Config.svg"},
	"aws_config_config_rule":                      {Service: "Config rule", Icon: "Management%20&%20Governance/AWS-Config.svg"},
	"aws_securityhub_finding_aggregator":          {Service: "Security Hub aggregator", Icon: "Security,%20Identity,%20&%20Compliance/AWS-Security-Hub.svg"},
	"aws_accessanalyzer_analyzer":                 {Service: "Access Analyzer"},
	"aws_ebs_encryption_by_default":               {Service: "EBS encryption default"},
	"aws_default_vpc":                             {Service: "Default VPC"},
	"aws_default_subnet":                          {Service: "Default subnet"},
	"aws_identitystore_group":                     {Service: "Identity Center group"},
	"aws_identitystore_user":                      {Service: "Identity Center user"},
	"aws_ssoadmin_permission_set":                 {Service: "Permission set"},
	"aws_redshift_subnet_group":                   {Service: "Redshift subnet group", ParentAttributes: []string{"subnet_ids"}},
	"aws_codestarnotifications_notification_rule": {Service: "Notification rule"},
	"aws_cloudtrail":                              {Service: "CloudTrail", Icon: "Management%20&%20Governance/AWS-CloudTrail.svg"},
	"aws_cloudwatch_log_group":                    {Service: "Log group", Icon: iconWatch},
	"aws_cloudwatch_metric_alarm":                 {Service: "Alarm", Icon: iconWatch},
	"aws_cloudwatch_dashboard":                    {Service: "Dashboard", Icon: iconWatch},
	"aws_ssm_parameter":                           {Service: "Parameter", Icon: "Management%20&%20Governance/AWS-Systems-Manager.svg"},
	"aws_efs_file_system":                         {Service: "EFS"},
	"aws_ebs_volume":                              {Service: "EBS volume", Icon: "Storage/Amazon-Elastic-Block-Store-EBS.svg"},
	"aws_backup_vault":                            {Service: "Backup vault", Icon: "Storage/AWS-Backup.svg"},
	"aws_backup_plan":                             {Service: "Backup plan", Icon: "Storage/AWS-Backup.svg"},
	"aws_kinesis_stream":                          {Service: "Kinesis", Icon: iconKinesis},
	"aws_kinesis_firehose_delivery_stream":        {Service: "Firehose", Icon: iconKinesis},
	"aws_msk_cluster":                             {Service: "MSK", ParentAttributes: []string{"client_subnets"}, Icon: "Analytics/Amazon-Managed-Streaming-for-Kafka.svg"},
	"aws_msk_serverless_cluster":                  {Service: "MSK Serverless", Icon: "Analytics/Amazon-Managed-Streaming-for-Kafka.svg"},
	"aws_opensearch_domain":                       {Service: "OpenSearch", Icon: "Analytics/Amazon-Elasticsearch-Service.svg"},
	"aws_elasticsearch_domain":                    {Service: "Elasticsearch", Icon: "Analytics/Amazon-Elasticsearch-Service.svg"},
	"aws_athena_workgroup":                        {Service: "Athena", Icon: "Analytics/Amazon-Athena.svg"},
	"aws_glue_job":                                {Service: "Glue job", Icon: "Analytics/AWS-Glue.svg"},
	"aws_glue_catalog_database":                   {Service: "Glue database", Icon: "Analytics/AWS-Glue.svg"},
	"aws_codedeploy_app":                          {Service: "CodeDeploy", Icon: "Developer%20Tools/AWS-CodeDeploy.svg"},
	"aws_codedeploy_deployment_group":             {Service: "Deployment group", Icon: "Developer%20Tools/AWS-CodeDeploy.svg"},
	"aws_default_route_table":                     {Service: "Default route table"},
	"aws_networkmanager_core_network":             {Service: "Cloud WAN"},
	"aws_networkmanager_global_network":           {Service: "Global network"},
	"aws_codepipeline":                            {Service: "CodePipeline", Icon: "Developer%20Tools/AWS-CodePipeline.svg"},
	"aws_codebuild_project":                       {Service: "CodeBuild", Icon: "Developer%20Tools/AWS-CodeBuild.svg"},
}

const (
	iconECS      = "Compute/Amazon-Elastic-Container-Service.svg"
	iconEKS      = "Compute/Amazon-Elastic-Kubernetes-Service.svg"
	iconCache    = "Database/Amazon-ElastiCache.svg"
	iconEvents   = "Application%20Integration/Amazon-EventBridge.svg"
	iconAPI      = "Networking%20&%20Content%20Delivery/Amazon-API-Gateway.svg"
	iconDNS      = "Networking%20&%20Content%20Delivery/Amazon-Route-53.svg"
	iconEndpoint = "Networking%20&%20Content%20Delivery/Amazon-VPC_Endpoints_light-bg.svg"
	iconCloudMap = "Networking%20&%20Content%20Delivery/AWS-Cloud-Map.svg"
	iconWatch    = "Management%20&%20Governance/Amazon-CloudWatch.svg"
	iconKinesis  = "Analytics/Amazon-Kinesis.svg"
)

// Networks lists, in order of preference, the attributes that place a resource
// or a module in a network when its catalog entry names none. A subnet is better
// evidence than a VPC, and a security group is the last resort.
var Networks = [][]string{
	{"subnet_ids", "subnet_id", "subnets", "vpc_subnet_ids", "vpc_zone_identifier", "client_subnets", "subnet_group_name", "db_subnet_group_name", "subnet_id_1"},
	{"vpc_id"},
	{"security_group_ids", "security_groups", "vpc_security_group_ids"},
}

// IsVPC reports whether a resource type is a VPC, which holds other resources.
func IsVPC(kind string) bool { return kind == "aws_vpc" || kind == "aws_default_vpc" }

// IsSubnet reports whether a resource type is a subnet.
func IsSubnet(kind string) bool { return kind == "aws_subnet" || kind == "aws_default_subnet" }

func Lookup(kind string) (Resource, bool) {
	if resource, ok := AWS[kind]; ok {
		return resource, true
	}
	if strings.HasPrefix(kind, "aws_iam_") || strings.HasPrefix(kind, "aws_route53_") || strings.HasPrefix(kind, "aws_cloudfront_") || strings.HasPrefix(kind, "aws_s3_") {
		return Resource{Service: kind, Global: true}, true
	}
	return Resource{}, false
}
