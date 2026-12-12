package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2authorizers"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsapigatewayv2integrations"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/jsii-runtime-go"
)

type route struct {
	method awsapigatewayv2.HttpMethod
	path   string
}

// publicRoutes answer without a token (design doc, Data model and API).
var publicRoutes = []route{
	{awsapigatewayv2.HttpMethod_GET, "/prelogin"},
}

// protectedRoutes need a valid Cognito token. Later stories add theirs here.
var protectedRoutes = []route{
	{awsapigatewayv2.HttpMethod_POST, "/sessions"},
	{awsapigatewayv2.HttpMethod_GET, "/profile"},
	{awsapigatewayv2.HttpMethod_POST, "/profile"},
	{awsapigatewayv2.HttpMethod_POST, "/profile/recovery-confirmed"},
	{awsapigatewayv2.HttpMethod_GET, "/items"},
	{awsapigatewayv2.HttpMethod_POST, "/items"},
	{awsapigatewayv2.HttpMethod_PUT, "/items/{id}"},
	{awsapigatewayv2.HttpMethod_DELETE, "/items/{id}"},
	{awsapigatewayv2.HttpMethod_POST, "/items/{id}/trash"},
	{awsapigatewayv2.HttpMethod_POST, "/items/{id}/restore"},
	{awsapigatewayv2.HttpMethod_DELETE, "/items/trash"},
}

// corsOrigins are the portal's own URL plus the extra ones in cdk.json, such as the local dev server.
func newHttpAPI(stack awscdk.Stack, name string, corsOrigins []string, cfg EnvConfig, pool awscognito.UserPool,
	client awscognito.UserPoolClient, fn awslambda.Function) awsapigatewayv2.HttpApi {

	origins := make([]*string, 0, len(corsOrigins))
	for _, o := range corsOrigins {
		origins = append(origins, jsii.String(o))
	}

	api := awsapigatewayv2.NewHttpApi(stack, jsii.String("HttpApi"), &awsapigatewayv2.HttpApiProps{
		ApiName:            jsii.String(name),
		CreateDefaultStage: jsii.Bool(false),
		CorsPreflight: &awsapigatewayv2.CorsPreflightOptions{
			AllowOrigins: &origins,
			AllowHeaders: jsii.Strings("authorization", "content-type"),
			AllowMethods: &[]awsapigatewayv2.CorsHttpMethod{
				awsapigatewayv2.CorsHttpMethod_GET, awsapigatewayv2.CorsHttpMethod_POST,
				awsapigatewayv2.CorsHttpMethod_PUT, awsapigatewayv2.CorsHttpMethod_DELETE,
			},
			MaxAge: awscdk.Duration_Hours(jsii.Number(1)),
		},
	})

	awsapigatewayv2.NewHttpStage(stack, jsii.String("DefaultStage"), &awsapigatewayv2.HttpStageProps{
		HttpApi:    api,
		StageName:  jsii.String("$default"),
		AutoDeploy: jsii.Bool(true),
		Throttle: &awsapigatewayv2.ThrottleSettings{
			RateLimit:  jsii.Number(cfg.ThrottleRate),
			BurstLimit: jsii.Number(cfg.ThrottleBurst),
		},
	})

	integration := awsapigatewayv2integrations.NewHttpLambdaIntegration(jsii.String("ApiIntegration"), fn, nil)
	authorizer := awsapigatewayv2authorizers.NewHttpUserPoolAuthorizer(jsii.String("CognitoAuthorizer"), pool,
		&awsapigatewayv2authorizers.HttpUserPoolAuthorizerProps{
			UserPoolClients: &[]awscognito.IUserPoolClient{client},
		})

	add := func(routes []route, auth awsapigatewayv2.IHttpRouteAuthorizer) {
		for _, r := range routes {
			api.AddRoutes(&awsapigatewayv2.AddRoutesOptions{
				Path:        jsii.String(r.path),
				Methods:     &[]awsapigatewayv2.HttpMethod{r.method},
				Integration: integration,
				Authorizer:  auth,
			})
		}
	}
	add(publicRoutes, awsapigatewayv2.NewHttpNoneAuthorizer())
	add(protectedRoutes, authorizer)

	return api
}
