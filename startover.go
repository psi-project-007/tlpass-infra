package main

import "github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"

// Start over when the master password and recovery key are both lost (TLP-042, TPASS-233): one
// more public route behind the recovery throttle. Its timer, cancel route, scheduler grants and
// the TOTP challenge grant are the lost MFA device and recovery ones.
func init() {
	publicRoutes = append(publicRoutes, route{method: awsapigatewayv2.HttpMethod_POST, path: "/recovery/start-over", rate: 2, burst: 5})
}
