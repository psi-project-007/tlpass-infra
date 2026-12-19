package main

import (
	"testing"

	"github.com/aws/aws-cdk-go/awscdk/v2/assertions"
	"github.com/aws/jsii-runtime-go"
)

// TPASS-158: DELETE /account needs a token, and the API may delete users of its own pool only.
func TestAccountDelete(t *testing.T) {
	defer jsii.Close()
	template := assertions.Template_FromStack(devStack(t), nil)
	template.HasResourceProperties(jsii.String("AWS::ApiGatewayV2::Route"), obj{"RouteKey": "DELETE /account", "AuthorizationType": "JWT"})
	template.HasResourceProperties(jsii.String("AWS::IAM::Policy"), obj{
		"PolicyName": assertions.Match_StringLikeRegexp(jsii.String("^ApiFunctionServiceRoleDefaultPolicy")),
		"PolicyDocument": obj{"Statement": assertions.Match_ArrayWith(&[]interface{}{
			obj{"Action": "cognito-idp:AdminDeleteUser", "Effect": "Allow",
				"Resource": obj{"Fn::GetAtt": assertions.Match_ArrayWith(&[]interface{}{assertions.Match_StringLikeRegexp(jsii.String("^UserPool")), "Arn"})}},
		})},
	})
}
