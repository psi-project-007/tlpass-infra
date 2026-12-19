package main

import (
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2/assertions"
	"github.com/aws/jsii-runtime-go"
)

// TPASS-221, TPASS-222, TPASS-226: the recovery routes are public and throttled on their own, and the
// API may answer a TOTP challenge in its own pool only.
func TestRecovery(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	for _, key := range []string{"POST /recovery/start", "POST /recovery/verify", "POST /recovery/mfa", "POST /recovery/complete", "POST /recovery/request-wait", "POST /recovery/start-over"} {
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": key, "AuthorizationType": "NONE"})
		template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Stage"), obj{"RouteSettings": obj{
			key: obj{"ThrottlingRateLimit": 2, "ThrottlingBurstLimit": 5},
		}})
	}
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^ApiFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{
			obj{"Action": "cognito-idp:AdminRespondToAuthChallenge", "Effect": "Allow",
				"Resource": obj{"Fn::GetAtt": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String("^UserPool")), "Arn"})}},
		})},
	})
}
