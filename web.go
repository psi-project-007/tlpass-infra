package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscloudfront"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscloudfrontorigins"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsdynamodb"
	"github.com/aws/aws-cdk-go/awscdk/v2/awsiam"
	"github.com/aws/aws-cdk-go/awscdk/v2/awss3"
	"github.com/aws/jsii-runtime-go"
)

// webDeploySub is the GitHub OIDC subject of tlpass-web's main branch. The org
// puts the owner and repository ids in the subject, like the tlpass-infra deploy role.
const webDeploySub = "repo:psi-project-007@349523484/tlpass-web@1441090069:ref:refs/heads/main"

// webCSP adds what a <meta> CSP cannot set. The page's own meta tag (tlpass-web
// vite.config.ts) lists the script and connect sources.
const webCSP = "frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'none'"

type web struct {
	bucket       awss3.Bucket
	distribution awscloudfront.Distribution
	url          string
}

// newWeb hosts the portal (DEC-026): a private bucket read only by CloudFront
// through origin access control, with security headers on every response.
func newWeb(stack awscdk.Stack, name string, cfg EnvConfig) web {
	bucket := awss3.NewBucket(stack, jsii.String("WebBucket"), &awss3.BucketProps{
		BucketName:        jsii.String(name + "-web-" + cfg.Account),
		BlockPublicAccess: awss3.BlockPublicAccess_BLOCK_ALL(),
		Encryption:        awss3.BucketEncryption_S3_MANAGED,
		EnforceSSL:        jsii.Bool(true),
		ObjectOwnership:   awss3.ObjectOwnership_BUCKET_OWNER_ENFORCED,
		// The deploy workflow refills it on every run, so nothing in it needs keeping,
		// but CloudFormation cannot delete a bucket that still has objects.
		RemovalPolicy: awscdk.RemovalPolicy_RETAIN,
	})

	headers := awscloudfront.NewResponseHeadersPolicy(stack, jsii.String("WebHeaders"), &awscloudfront.ResponseHeadersPolicyProps{
		ResponseHeadersPolicyName: jsii.String(name + "-web"),
		SecurityHeadersBehavior: &awscloudfront.ResponseSecurityHeadersBehavior{
			ContentSecurityPolicy: &awscloudfront.ResponseHeadersContentSecurityPolicy{
				ContentSecurityPolicy: jsii.String(webCSP), Override: jsii.Bool(true),
			},
			ContentTypeOptions: &awscloudfront.ResponseHeadersContentTypeOptions{Override: jsii.Bool(true)},
			FrameOptions: &awscloudfront.ResponseHeadersFrameOptions{
				FrameOption: awscloudfront.HeadersFrameOption_DENY, Override: jsii.Bool(true),
			},
			ReferrerPolicy: &awscloudfront.ResponseHeadersReferrerPolicy{
				ReferrerPolicy: awscloudfront.HeadersReferrerPolicy_NO_REFERRER, Override: jsii.Bool(true),
			},
			StrictTransportSecurity: &awscloudfront.ResponseHeadersStrictTransportSecurity{
				AccessControlMaxAge: awscdk.Duration_Days(jsii.Number(365)),
				IncludeSubdomains:   jsii.Bool(true),
				Override:            jsii.Bool(true),
			},
		},
		CustomHeadersBehavior: &awscloudfront.ResponseCustomHeadersBehavior{
			CustomHeaders: &[]*awscloudfront.ResponseCustomHeader{{
				Header:   jsii.String("Permissions-Policy"),
				Value:    jsii.String("camera=(), microphone=(), geolocation=(), payment=(), usb=()"),
				Override: jsii.Bool(true),
			}},
		},
	})

	distribution := awscloudfront.NewDistribution(stack, jsii.String("WebDistribution"), &awscloudfront.DistributionProps{
		Comment:           jsii.String(name + " portal"),
		DefaultRootObject: jsii.String("index.html"),
		PriceClass:        awscloudfront.PriceClass_PRICE_CLASS_100,
		HttpVersion:       awscloudfront.HttpVersion_HTTP2_AND_3,
		DefaultBehavior: &awscloudfront.BehaviorOptions{
			Origin:                awscloudfrontorigins.S3BucketOrigin_WithOriginAccessControl(bucket, nil),
			ViewerProtocolPolicy:  awscloudfront.ViewerProtocolPolicy_REDIRECT_TO_HTTPS,
			CachePolicy:           awscloudfront.CachePolicy_CACHING_OPTIMIZED(),
			ResponseHeadersPolicy: headers,
			Compress:              jsii.Bool(true),
		},
		// The portal is one page. Any unknown path serves it rather than an S3 error.
		ErrorResponses: &[]*awscloudfront.ErrorResponse{
			{HttpStatus: jsii.Number(403), ResponseHttpStatus: jsii.Number(200), ResponsePagePath: jsii.String("/index.html")},
			{HttpStatus: jsii.Number(404), ResponseHttpStatus: jsii.Number(200), ResponsePagePath: jsii.String("/index.html")},
		},
	})

	return web{bucket: bucket, distribution: distribution, url: "https://" + *distribution.DistributionDomainName()}
}

// newWebDeployRole lets tlpass-web's main branch upload the portal, invalidate the
// cache, and read this stack's outputs for the build settings. Its post-deploy e2e job may
// also read dev records and backdate a fake sign-up's code (TPASS-129 step 3).
func newWebDeployRole(stack awscdk.Stack, name string, cfg EnvConfig, w web, table awsdynamodb.Table) {
	provider := "arn:aws:iam::" + cfg.Account + ":oidc-provider/token.actions.githubusercontent.com"
	role := awsiam.NewRole(stack, jsii.String("WebDeployRole"), &awsiam.RoleProps{
		RoleName: jsii.String(name + "-web-deploy"),
		AssumedBy: awsiam.NewWebIdentityPrincipal(jsii.String(provider), &map[string]interface{}{
			"StringEquals": map[string]interface{}{
				"token.actions.githubusercontent.com:aud": "sts.amazonaws.com",
				"token.actions.githubusercontent.com:sub": webDeploySub,
			},
		}),
		MaxSessionDuration: awscdk.Duration_Hours(jsii.Number(1)),
	})
	w.bucket.GrantReadWrite(role, nil)
	w.distribution.GrantCreateInvalidation(role)
	role.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("cloudformation:DescribeStacks"),
		Resources: jsii.Strings(*stack.StackId()),
	}))
	// Dev table only (this role exists only in tlpass-dev): read records for the persistence
	// checks, and update nothing but a code's expiry and send time and the sign-in lockout.
	role.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("dynamodb:GetItem"),
		Resources: jsii.Strings(*table.TableArn()),
	}))
	role.AddToPolicy(awsiam.NewPolicyStatement(&awsiam.PolicyStatementProps{
		Actions:   jsii.Strings("dynamodb:UpdateItem"),
		Resources: jsii.Strings(*table.TableArn()),
		Conditions: &map[string]interface{}{
			"ForAllValues:StringEquals": map[string]interface{}{"dynamodb:Attributes": backdateAttributes},
			"StringEqualsIfExists":      map[string]interface{}{"dynamodb:ReturnValues": "NONE"},
		},
	}))
}

// backdateAttributes are all the attributes the e2e backdating updates may name: the key
// (their condition is attribute_exists(PK)), the two code timestamps, and the lockout map,
// whose lockedUntil the lockout test moves into the past (TPASS-141; IAM can only name
// top-level attributes). Verification state such as emailVerifiedAt or verifyCodeHash
// cannot be named, so it cannot be written.
var backdateAttributes = []string{"PK", "SK", "verifyExpiresAt", "verifySentAt", "lockout"}
