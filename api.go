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
	// rate and burst, when set, throttle this route below the stage default.
	rate, burst float64
}

func (r route) key() string { return string(r.method) + " " + r.path }

// publicRoutes answer without a token (design doc, Data model and API). They are
// throttled on their own, so anonymous callers cannot use up the stage limit (TPASS-134).
var publicRoutes = []route{
	{method: awsapigatewayv2.HttpMethod_GET, path: "/prelogin", rate: 5, burst: 10},
	// Email verification runs before the first login (TLP-002, TPASS-127). Guessing is
	// also capped by 5 wrong codes per code, and resends by 1 a minute and 5 a day.
	{method: awsapigatewayv2.HttpMethod_POST, path: "/verify-email", rate: 5, burst: 10},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/verify-email/resend", rate: 2, burst: 5},
	// The sign-in proxy (DEC-037): every Cognito call of the portal, token refreshes included.
	{method: awsapigatewayv2.HttpMethod_POST, path: "/cognito", rate: 10, burst: 20},
}

// testInboxRoute lets the e2e tests read codes sent to reserved .test addresses. Dev only.
var testInboxRoute = route{method: awsapigatewayv2.HttpMethod_GET, path: "/test-inbox", rate: 5, burst: 10}

// protectedRoutes need a valid Cognito token. Later stories add theirs here.
var protectedRoutes = []route{
	{method: awsapigatewayv2.HttpMethod_POST, path: "/sessions"},
	{method: awsapigatewayv2.HttpMethod_DELETE, path: "/sessions/current"}, // logout (TPASS-142)
	{method: awsapigatewayv2.HttpMethod_GET, path: "/sessions"},            // sessions list (TPASS-153)
	{method: awsapigatewayv2.HttpMethod_DELETE, path: "/sessions/{id}"},    // end one session (TPASS-153)
	{method: awsapigatewayv2.HttpMethod_DELETE, path: "/sessions"},         // ?others=true (TPASS-153)
	{method: awsapigatewayv2.HttpMethod_GET, path: "/profile"},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/profile"},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/profile/recovery-confirmed"},
	{method: awsapigatewayv2.HttpMethod_PUT, path: "/profile/recovery-key"}, // replace the recovery key (TPASS-230)
	{method: awsapigatewayv2.HttpMethod_PUT, path: "/profile/settings"}, // auto-lock settings (TPASS-166)
	{method: awsapigatewayv2.HttpMethod_GET, path: "/items"},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/items"},
	{method: awsapigatewayv2.HttpMethod_PUT, path: "/items/{id}"},
	{method: awsapigatewayv2.HttpMethod_DELETE, path: "/items/{id}"},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/items/{id}/trash"},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/items/{id}/restore"},
	{method: awsapigatewayv2.HttpMethod_DELETE, path: "/items/trash"},
	{method: awsapigatewayv2.HttpMethod_POST, path: "/unlock/failed"},    // wrong-unlock count (TPASS-174)
	{method: awsapigatewayv2.HttpMethod_POST, path: "/unlock/succeeded"}, // resets it (TPASS-174)
}

// corsOrigins are the portal's own URL plus the extra ones in cdk.json, such as the local dev server.
func newHttpAPI(stack awscdk.Stack, name string, corsOrigins []string, cfg EnvConfig, pool awscognito.UserPool,
	clients []awscognito.IUserPoolClient, fn awslambda.Function) awsapigatewayv2.HttpApi {

	origins := make([]*string, 0, len(corsOrigins))
	for _, o := range corsOrigins {
		origins = append(origins, jsii.String(o))
	}

	api := awsapigatewayv2.NewHttpApi(stack, jsii.String("HttpApi"), &awsapigatewayv2.HttpApiProps{
		ApiName:            jsii.String(name),
		CreateDefaultStage: jsii.Bool(false),
		CorsPreflight: &awsapigatewayv2.CorsPreflightOptions{
			AllowOrigins: &origins,
			// Amplify's Cognito calls, which the sign-in proxy takes (DEC-037), send the
			// operation in x-amz-target, plus x-amz-user-agent and cache-control.
			AllowHeaders: jsii.Strings("authorization", "content-type", "x-amz-target", "x-amz-user-agent", "cache-control"),
			AllowMethods: &[]awsapigatewayv2.CorsHttpMethod{
				awsapigatewayv2.CorsHttpMethod_GET, awsapigatewayv2.CorsHttpMethod_POST,
				awsapigatewayv2.CorsHttpMethod_PUT, awsapigatewayv2.CorsHttpMethod_DELETE,
			},
			MaxAge: awscdk.Duration_Hours(jsii.Number(1)),
		},
	})

	stage := awsapigatewayv2.NewHttpStage(stack, jsii.String("DefaultStage"), &awsapigatewayv2.HttpStageProps{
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
			// Tokens from either app client while both exist (DEC-037).
			UserPoolClients: &clients,
		})

	routeSettings := map[string]interface{}{}
	add := func(routes []route, auth awsapigatewayv2.IHttpRouteAuthorizer) {
		for _, r := range routes {
			added := api.AddRoutes(&awsapigatewayv2.AddRoutesOptions{
				Path:        jsii.String(r.path),
				Methods:     &[]awsapigatewayv2.HttpMethod{r.method},
				Integration: integration,
				Authorizer:  auth,
			})
			if r.rate > 0 {
				routeSettings[r.key()] = map[string]interface{}{"ThrottlingRateLimit": r.rate, "ThrottlingBurstLimit": r.burst}
				// Route settings name a route key, which must exist before the stage refers to it.
				for _, rt := range *added {
					stage.Node().AddDependency(rt)
				}
			}
		}
	}
	public := publicRoutes
	if cfg.TestInbox {
		public = append(append([]route{}, publicRoutes...), testInboxRoute)
	}
	add(public, awsapigatewayv2.NewHttpNoneAuthorizer())
	add(protectedRoutes, authorizer)

	// The L2 stage has no per-route settings yet, so set them on the underlying CfnStage.
	if len(routeSettings) > 0 {
		cfn := stage.Node().DefaultChild().(awsapigatewayv2.CfnStage)
		cfn.AddPropertyOverride(jsii.String("RouteSettings"), routeSettings)
	}

	return api
}
