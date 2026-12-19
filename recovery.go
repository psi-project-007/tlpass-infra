package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/jsii-runtime-go"
)

// Forgot master password with the recovery key (TLP-038, TPASS-221 to TPASS-223): four public
// routes behind the same hard throttle as the lost MFA device routes, since each step checks
// a secret.
func init() {
	for _, path := range []string{"/recovery/start", "/recovery/verify", "/recovery/mfa", "/recovery/complete"} {
		publicRoutes = append(publicRoutes, route{method: awsapigatewayv2.HttpMethod_POST, path: path, rate: 2, burst: 5})
	}
}

// allowRecovery lets the API function answer the TOTP challenge of the sign-in it starts with
// a temporary password (TPASS-222 step 4). AdminSetUserPassword comes with the master password
// change and AdminInitiateAuth with the lost MFA device grants; together these are the only
// admin actions recovery uses, on this pool only.
func allowRecovery(api awslambda.Function, pool awscognito.UserPool) {
	api.AddToRolePolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("cognito-idp:AdminRespondToAuthChallenge"),
		Resources: jsii.Strings(*pool.UserPoolArn()),
	}))
}
