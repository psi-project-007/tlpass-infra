package main

import "github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"

// Recovery without the authenticator (TLP-039, TPASS-226): one more public route behind the
// recovery throttle. Its timer, cancel route and scheduler grants are the lost MFA device ones.
func init() {
	publicRoutes = append(publicRoutes, route{method: awsapigatewayv2.HttpMethod_POST, path: "/recovery/request-wait", rate: 2, burst: 5})
}
