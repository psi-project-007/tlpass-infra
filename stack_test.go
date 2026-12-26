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
	return devStackWith(t, obj{})
}

// devStackWith builds tlpass-dev with extra settings on top of the test defaults.
func devStackWith(t *testing.T, extra obj) awscdk.Stack {
	fakeDist(t)
	dev := obj{
		"account": "111111111111", "tableRead": 2, "tableWrite": 2, "gsiRead": 1, "gsiWrite": 1,
		"throttleRate": 20, "throttleBurst": 40, "corsOrigins": []string{"https://example.test"},
	}
	for k, v := range extra {
		dev[k] = v
	}
	app := awscdk.NewApp(&awscdk.AppProps{Context: &obj{"tlpass": obj{"dev": dev}}})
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
	template.ResourcePropertiesCountIs(jsii.String("AWS::Logs::LogGroup"), obj{"RetentionInDays": logRetentionDays}, jsii.Number(4)) // three functions and the probe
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
	// The original public client stays unchanged (no replacement) while the signin client
	// with its secret is added beside it (DEC-037); the third is the server-side client of the
	// lost MFA device check (TLP-008).
	template.ResourceCountIs(jsii.String("AWS::Cognito::UserPoolClient"), jsii.Number(3))
	template.HasResourceProperties(jsii.String("AWS::Cognito::UserPoolClient"), obj{
		"ClientName": "tlpass-dev-web", "GenerateSecret": false,
	})
	template.HasResourceProperties(jsii.String("AWS::Cognito::UserPoolClient"), obj{
		"ClientName":            "tlpass-dev-signin",
		"GenerateSecret":        true,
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
	// Plus CDK's custom resource that reads the app client secret at deploy (DEC-037).
	template.ResourceCountIs(jsii.String("AWS::Lambda::Function"), jsii.Number(4))

	// The triggers role can only put, read and update single items in the table (TPASS-122,
	// TPASS-139): no query, scan or delete.
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^TriggersFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": []interface{}{obj{
			"Action": []string{"dynamodb:PutItem", "dynamodb:GetItem", "dynamodb:UpdateItem"},
			"Effect": "Allow", "Resource": assertions.Match_AnyValue(),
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
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
		"RouteKey": "PUT /profile/recovery-key", "AuthorizationType": "JWT",
	})
	template.ResourcePropertiesCountIs(jsii.String("AWS::ApiGatewayV2::Route"), obj{"AuthorizationType": "JWT"},
		jsii.Number(len(protectedRoutes)))
	template.HasOutput(jsii.String("ApiUrl"), obj{})
	for _, key := range []string{"POST /unlock/failed", "POST /unlock/succeeded"} {
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{
			"RouteKey": key, "AuthorizationType": "JWT",
		})
	}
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
	// TPASS-129: the e2e job may read the dev table and update only a code's timing fields.
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyDocument": assertions.Match_ObjectLike(&obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{
			assertions.Match_ObjectLike(&obj{"Action": "dynamodb:GetItem", "Effect": "Allow"}),
			assertions.Match_ObjectLike(&obj{"Action": "dynamodb:UpdateItem", "Condition": obj{
				"ForAllValues:StringEquals": obj{"dynamodb:Attributes": backdateAttributes},
				"StringEqualsIfExists":      obj{"dynamodb:ReturnValues": "NONE"},
			}}),
		})}),
		"Roles": []interface{}{obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("WebDeployRole"))}},
	})
	for _, o := range []string{"AppUrl", "AppBucket", "DistributionId"} {
		template.HasOutput(jsii.String(o), obj{})
	}
}

// TPASS-127: the verification routes are public and throttled on their own; the test
// inbox exists only where the config turns it on.
func TestVerifyEmailRoutes(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	for _, key := range []string{"POST /verify-email", "POST /verify-email/resend"} {
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": key, "AuthorizationType": "NONE"})
	}
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Stage"), obj{"RouteSettings": obj{
		"GET /prelogin":             obj{"ThrottlingRateLimit": 5, "ThrottlingBurstLimit": 10},
		"POST /verify-email":        obj{"ThrottlingRateLimit": 5, "ThrottlingBurstLimit": 10},
		"POST /verify-email/resend": obj{"ThrottlingRateLimit": 2, "ThrottlingBurstLimit": 5},
		"POST /cognito":             obj{"ThrottlingRateLimit": 10, "ThrottlingBurstLimit": 20},
	}})
	template.ResourcePropertiesCountIs(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": "GET /test-inbox"}, jsii.Number(0))
	template.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"TEST_MAILBOX": "on"}}}, jsii.Number(0))

	on := assertions.Template_FromStack(devStackWith(t, obj{"testInbox": true}), nil)
	on.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": "GET /test-inbox", "AuthorizationType": "NONE"})
	for _, fn := range []string{"tlpass-dev-api", "tlpass-dev-triggers"} {
		on.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
			"FunctionName": fn, "Environment": obj{"Variables": obj{"TEST_MAILBOX": "on"}},
		})
	}
	on.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"FunctionName": "tlpass-dev-cleanup", "Environment": obj{"Variables": obj{"TEST_MAILBOX": "on"}}}, jsii.Number(0))
}

// TPASS-125: with a key parameter and a sender, both code senders get them and may read
// only that parameter. Without them nothing reads SSM.
func TestBrevoKeyAccess(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.ResourcePropertiesCountIs(jsii.String("AWS::IAM::Policy"), obj{"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{
		obj{"Action": "ssm:GetParameter", "Effect": "Allow", "Resource": assertions.Match_AnyValue()}})}}, jsii.Number(0))

	on := assertions.Template_FromStack(devStackWith(t, obj{"brevoKeyParam": "/tlpass/dev/brevo/api-key", "mailFrom": "no-reply@example.test"}), nil)
	for _, fn := range []string{"tlpass-dev-api", "tlpass-dev-triggers"} {
		on.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{"FunctionName": fn, "Environment": obj{"Variables": obj{
			"BREVO_KEY_PARAM": "/tlpass/dev/brevo/api-key", "MAIL_FROM": "no-reply@example.test",
		}}})
	}
	for _, role := range []string{"^ApiFunctionServiceRoleDefaultPolicy", "^TriggersFunctionServiceRoleDefaultPolicy"} {
		on.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
			"PolicyName": assertions.Match_StringLikeRegexp(jsii.String(role)),
			"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{obj{
				"Action": "ssm:GetParameter", "Effect": "Allow",
				"Resource": obj{"Fn::Join": []interface{}{"", []interface{}{"arn:", obj{"Ref": "AWS::Partition"},
					":ssm:eu-central-1:111111111111:parameter/tlpass/dev/brevo/api-key"}}},
			}})},
		})
	}
}

// TPASS-128: the cleanup runs daily with the pool id, may delete only that pool's users,
// and may only query and delete in the table.
func TestCleanup(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-cleanup", "ReservedConcurrentExecutions": 1,
		"Environment": obj{"Variables": obj{"USER_POOL_ID": obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPool"))}}},
	})
	template.HasResourceProperties(jsii.String("AWS::Events::Rule"), obj{
		"ScheduleExpression": "cron(0 3 * * ? *)",
		"Targets":            assertions.Match_ArrayWith(&[]interface{}{assertions.Match_ObjectLike(&obj{"Arn": obj{"Fn::GetAtt": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String("^CleanupFunction"))})}})}),
	})
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^CleanupFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": []interface{}{
			obj{"Action": []interface{}{"dynamodb:Query", "dynamodb:GetItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem"}, "Effect": "Allow", "Resource": assertions.Match_AnyValue()},
			obj{"Action": "dynamodb:Query", "Effect": "Allow", "Resource": assertions.Match_AnyValue()},
			obj{"Action": "cognito-idp:AdminDeleteUser", "Effect": "Allow", "Resource": obj{"Fn::GetAtt": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String("^UserPool"))})}},
		}, "Version": "2012-10-17"},
	})
}

// TPASS-140: with a Turnstile secret parameter, only the triggers function gets its name
// and may read only that parameter. Without it nothing reads SSM.
func TestTurnstileSecretAccess(t *testing.T) {
	defer jsii.Close()
	off := assertions.Template_FromStack(devStack(t), nil)
	off.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"TURNSTILE_SECRET_PARAM": assertions.Match_AnyValue()}}}, jsii.Number(0))

	on := assertions.Template_FromStack(devStackWith(t, obj{"turnstileSecretParam": "/tlpass/dev/turnstile/secret"}), nil)
	on.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-triggers", "Environment": obj{"Variables": obj{"TURNSTILE_SECRET_PARAM": "/tlpass/dev/turnstile/secret"}},
	})
	on.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"TURNSTILE_SECRET_PARAM": assertions.Match_AnyValue()}}}, jsii.Number(1))
	secret := obj{
		"Action": "ssm:GetParameter", "Effect": "Allow",
		"Resource": obj{"Fn::Join": []interface{}{"", []interface{}{"arn:", obj{"Ref": "AWS::Partition"},
			":ssm:eu-central-1:111111111111:parameter/tlpass/dev/turnstile/secret"}}},
	}
	on.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName":     assertions.Match_StringLikeRegexp(jsii.String("^TriggersFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{secret})},
	})
	on.ResourcePropertiesCountIs(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName":     assertions.Match_StringLikeRegexp(jsii.String("^ApiFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{secret})},
	}, jsii.Number(0))
}

// DEC-037: the sign-in proxy is a public route, Amplify's Cognito headers pass CORS, and the
// API function alone gets the app client's id and secret, which the client now has.
func TestSigninProxy(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": "POST /cognito", "AuthorizationType": "NONE"})
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Api"), obj{"CorsConfiguration": obj{
		"AllowHeaders": assertions.Match_ArrayWith(&[]interface{}{"x-amz-target", "x-amz-user-agent", "cache-control"}),
	}})
	template.HasResourceProperties(jsii.String("AWS::Lambda::Function"), obj{
		"FunctionName": "tlpass-dev-api",
		"Environment": obj{"Variables": obj{
			"USER_POOL_CLIENT_ID":     obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPoolSigninClient"))},
			"USER_POOL_CLIENT_SECRET": assertions.Match_AnyValue(),
		}},
	})
	template.ResourcePropertiesCountIs(jsii.String("AWS::Lambda::Function"),
		obj{"Environment": obj{"Variables": obj{"USER_POOL_CLIENT_SECRET": assertions.Match_AnyValue()}}}, jsii.Number(1))
	// Both portals can be deployed: each reads its own client id from the outputs.
	template.HasOutput(jsii.String("UserPoolClientId"), obj{"Value": obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPoolWebClient"))}})
	template.HasOutput(jsii.String("SigninClientId"), obj{"Value": obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPoolSigninClient"))}})
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Authorizer"), obj{"JwtConfiguration": obj{
		"Audience": assertions.Match_ArrayWith(&[]interface{}{
			obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPoolWebClient"))},
			obj{"Ref": assertions.Match_StringLikeRegexp(jsii.String("^UserPoolSigninClient"))},
		}),
	}})
}
