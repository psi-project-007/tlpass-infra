package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/assertions"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslogs"
	"github.com/aws/jsii-runtime-go"
)

type obj = map[string]interface{}

// fakeDist makes the folders the tlpass-api build would produce.
func fakeDist(t *testing.T) {
	dir := t.TempDir()
	for _, fn := range []string{"api", "triggers"} {
		if err := os.MkdirAll(filepath.Join(dir, fn), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, fn, "bootstrap"), []byte("stub"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TLPASS_API_DIST", dir)
}

func devStack(t *testing.T) awscdk.Stack {
	fakeDist(t)
	app := awscdk.NewApp(&awscdk.AppProps{Context: &obj{
		"tlpass": obj{
			"dev": obj{
				"account": "111111111111", "tableRead": 2, "tableWrite": 2, "gsiRead": 1, "gsiWrite": 1,
				"throttleRate": 20, "throttleBurst": 40, "corsOrigins": []string{"https://example.test"},
			},
		},
	}})
	return NewTlpassStack(app, "dev")
}

func TestStackTagsAndLogRetention(t *testing.T) {
	defer jsii.Close()
	stack := devStack(t)

	// A bare log group with no retention gets the default from the aspect.
	awslogs.NewCfnLogGroup(stack, jsii.String("Probe"), &awslogs.CfnLogGroupProps{})

	template := assertions.Template_FromStack(stack, nil)
	template.HasResourceProperties(jsii.String("AWS::Logs::LogGroup"), obj{
		"RetentionInDays": logRetentionDays,
		"Tags": assertions.Match_ArrayWith(&[]interface{}{
			obj{"Key": "app", "Value": "tlpass"},
			obj{"Key": "env", "Value": "dev"},
		}),
	})
	template.ResourcePropertiesCountIs(jsii.String("AWS::Logs::LogGroup"), obj{"RetentionInDays": logRetentionDays}, jsii.Number(3))
}

func TestTable(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::DynamoDB::Table"), obj{
		"TableName":               "tlpass-dev",
		"ProvisionedThroughput":   obj{"ReadCapacityUnits": 2, "WriteCapacityUnits": 2},
		"TimeToLiveSpecification": obj{"AttributeName": "ttl", "Enabled": true},
		"LocalSecondaryIndexes":   assertions.Match_ArrayWith(&[]interface{}{assertions.Match_ObjectLike(&obj{"IndexName": "LSI1"})}),
		"GlobalSecondaryIndexes": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_ObjectLike(&obj{
			"IndexName": "GSI1", "ProvisionedThroughput": obj{"ReadCapacityUnits": 1, "WriteCapacityUnits": 1},
		})}),
	})
}

func TestUserPool(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::Cognito::UserPool"), obj{
		"MfaConfiguration":       "ON",
		"EnabledMfas":            []string{"SOFTWARE_TOKEN_MFA"},
		"UsernameAttributes":     []string{"email"},
		"UserPoolTier":           "LITE",
		"AccountRecoverySetting": obj{"RecoveryMechanisms": []obj{{"Name": "admin_only", "Priority": 1}}},
		"LambdaConfig":           assertions.Match_ObjectLike(&obj{"PreSignUp": assertions.Match_AnyValue()}),
	})
	template.HasResourceProperties(jsii.String("AWS::Cognito::UserPoolClient"), obj{
		"GenerateSecret":        false,
		"EnableTokenRevocation": true,
		// TPASS-162: a sign-in lasts 7 days, then a full login with MFA (TLP-013).
		"RefreshTokenValidity": 10080,
		"TokenValidityUnits":   assertions.Match_ObjectLike(&obj{"RefreshToken": "minutes"}),
		"ExplicitAuthFlows": assertions.Match_ArrayWith(&[]interface{}{
			"ALLOW_ADMIN_USER_PASSWORD_AUTH", "ALLOW_USER_SRP_AUTH", "ALLOW_REFRESH_TOKEN_AUTH",
		}),
	})
}

func TestFunctions(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"), obj{
		"Runtime": "provided.al2023", "Architectures": []string{"arm64"},
		"MemorySize": 128, "ReservedConcurrentExecutions": reservedConcurrency,
	}, jsii.Number(2))

	// The triggers role can only put items in the table (TPASS-122).
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^TriggersFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": []interface{}{obj{
			"Action": "dynamodb:PutItem", "Effect": "Allow", "Resource": assertions.Match_AnyValue(),
		}}, "Version": "2012-10-17"},
	})
}

func TestHttpAPI(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Stage"), obj{
		"StageName":            "$default",
		"DefaultRouteSettings": obj{"ThrottlingRateLimit": 20, "ThrottlingBurstLimit": 40},
		// TPASS-134: the public route has its own, lower throttle.
		"RouteSettings": obj{"GET /prelogin": obj{"ThrottlingRateLimit": 5, "ThrottlingBurstLimit": 10}},
	})
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
		"RouteKey": "GET /prelogin", "AuthorizationType": "NONE",
	})
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
		"RouteKey": "POST /sessions", "AuthorizationType": "JWT",
	})
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
		"RouteKey": "DELETE /sessions/current", "AuthorizationType": "JWT",
	})
	for _, key := range []string{"GET /sessions", "DELETE /sessions/{id}", "DELETE /sessions"} {
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
			"RouteKey": key, "AuthorizationType": "JWT",
		})
	}
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
		"RouteKey": "PUT /profile/settings", "AuthorizationType": "JWT",
	})
	template.ResourcePropertiesCountIs(jsii.String("AWS::ApiGatewayV2::Route"), obj{"AuthorizationType": "JWT"},
		jsii.Number(len(protectedRoutes)))
	template.HasOutput(jsii.String("ApiUrl"), obj{})
}

func TestWeb(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::S3::Bucket"), obj{
		"BucketName": "tlpass-dev-web-111111111111",
		"PublicAccessBlockConfiguration": obj{
			"BlockPublicAcls": true, "BlockPublicPolicy": true, "IgnorePublicAcls": true, "RestrictPublicBuckets": true,
		},
	})
	template.HasResource(jsii.String("AWS::S3::Bucket"), obj{"DeletionPolicy": "Retain"})
	template.ResourceCountIs(jsii.String("AWS::CloudFront::OriginAccessControl"), jsii.Number(1))
	template.HasResourceProperties(jsii.String("AWS::CloudFront::Distribution"), obj{
		"DistributionConfig": assertions.Match_ObjectLike(&obj{
			"DefaultRootObject": "index.html",
			"PriceClass":        "PriceClass_100",
			"DefaultCacheBehavior": assertions.Match_ObjectLike(&obj{
				"ViewerProtocolPolicy": "redirect-to-https",
			}),
		}),
	})
	template.HasResourceProperties(jsii.String("AWS::CloudFront::ResponseHeadersPolicy"), obj{
		"ResponseHeadersPolicyConfig": assertions.Match_ObjectLike(&obj{
			"SecurityHeadersConfig": assertions.Match_ObjectLike(&obj{
				"ContentSecurityPolicy": obj{"ContentSecurityPolicy": webCSP, "Override": true},
				"FrameOptions":          obj{"FrameOption": "DENY", "Override": true},
			}),
		}),
	})

	// The API accepts the portal's CloudFront URL and the origins from cdk.json.
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Api"), obj{
		"CorsConfiguration": assertions.Match_ObjectLike(&obj{
			"AllowOrigins": assertions.Match_ArrayWith(&[]interface{}{
				obj{"Fn::Join": assertions.Match_AnyValue()},
				"https://example.test",
			}),
		}),
	})

	template.HasResourceProperties(jsii.String("AWS::IAM::Role"), obj{
		"RoleName": "tlpass-dev-web-deploy",
		"AssumeRolePolicyDocument": assertions.Match_ObjectLike(&obj{
			"Statement": []interface{}{assertions.Match_ObjectLike(&obj{
				"Condition": obj{"StringEquals": obj{
					"token.actions.githubusercontent.com:aud": "sts.amazonaws.com",
					"token.actions.githubusercontent.com:sub": webDeploySub,
				}},
			})},
		}),
	})
	for _, o := range []string{"AppUrl", "AppBucket", "DistributionId"} {
		template.HasOutput(jsii.String(o), obj{})
	}
}
