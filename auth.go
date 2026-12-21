package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/aws-cdk-go/awscdk/v2/awscognito"
	"github.com/aws/aws-cdk-go/awscdk/v2/awslambda"
	"github.com/aws/jsii-runtime-go"
)

// newUserPool creates the Cognito Lite pool. The password Cognito sees is the Auth Hash
// from tlpass-crypto, so the policy is the minimum; MFA is TOTP only and Cognito sends no email.
func newUserPool(stack awscdk.Stack, name string, triggers awslambda.Function, removal awscdk.RemovalPolicy) (awscognito.UserPool, awscognito.UserPoolClient) {
	pool := awscognito.NewUserPool(stack, jsii.String("UserPool"), &awscognito.UserPoolProps{
		UserPoolName:        jsii.String(name),
		FeaturePlan:         awscognito.FeaturePlan_LITE,
		SelfSignUpEnabled:   jsii.Bool(true),
		SignInAliases:       &awscognito.SignInAliases{Email: jsii.Bool(true)},
		SignInCaseSensitive: jsii.Bool(false),
		// The pre-signup trigger confirms the user and sends its own code (TLP-002); Cognito never sends one.
		AutoVerify:      &awscognito.AutoVerifiedAttrs{Email: jsii.Bool(false)},
		Mfa:             awscognito.Mfa_REQUIRED,
		MfaSecondFactor: &awscognito.MfaSecondFactor{Otp: jsii.Bool(true), Sms: jsii.Bool(false)},
		AccountRecovery: awscognito.AccountRecovery_NONE,
		PasswordPolicy: &awscognito.PasswordPolicy{
			MinLength:        jsii.Number(8),
			RequireLowercase: jsii.Bool(false),
			RequireUppercase: jsii.Bool(false),
			RequireDigits:    jsii.Bool(false),
			RequireSymbols:   jsii.Bool(false),
		},
		LambdaTriggers: &awscognito.UserPoolTriggers{
			PreSignUp:          triggers,
			PreAuthentication:  triggers,
			PostAuthentication: triggers,
		},
		RemovalPolicy: removal,
	})

	client := pool.AddClient(jsii.String("WebClient"), &awscognito.UserPoolClientOptions{
		UserPoolClientName: jsii.String(name + "-web"),
		AuthFlows: &awscognito.AuthFlow{
			UserSrp:           jsii.Bool(true),
			AdminUserPassword: jsii.Bool(true),
		},
		// Only the API's sign-in proxy holds the secret (DEC-037): Cognito refuses a sign-in
		// step without SECRET_HASH, so every password answer passes the proxy, which counts the
		// wrong ones for the sign-in lockout (TLP-005). Adding a secret replaces the client.
		GenerateSecret:             jsii.Bool(true),
		DisableOAuth:               jsii.Bool(true),
		AccessTokenValidity:        awscdk.Duration_Hours(jsii.Number(1)),
		IdTokenValidity:            awscdk.Duration_Hours(jsii.Number(1)),
		RefreshTokenValidity:       awscdk.Duration_Days(jsii.Number(7)),
		EnableTokenRevocation:      jsii.Bool(true),
		PreventUserExistenceErrors: jsii.Bool(true),
	})

	return pool, client
}
