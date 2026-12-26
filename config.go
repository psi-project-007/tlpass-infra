package main

import (
	"encoding/json"
	"fmt"

	"github.com/aws/constructs-go/constructs/v10"
	"github.com/aws/jsii-runtime-go"
)

// EnvConfig holds the per-environment settings from cdk.json context "tlpass.<env>".
// Numbers are float64 so they pass straight to jsii.Number.
type EnvConfig struct {
	Account       string   `json:"account"`
	TableRead     float64  `json:"tableRead"`
	TableWrite    float64  `json:"tableWrite"`
	GsiRead       float64  `json:"gsiRead"`
	GsiWrite      float64  `json:"gsiWrite"`
	ThrottleRate  float64  `json:"throttleRate"`
	ThrottleBurst float64  `json:"throttleBurst"`
	ApiDomain     string   `json:"apiDomain"`
	AppDomain     string   `json:"appDomain"`
	CorsOrigins   []string `json:"corsOrigins"`
	// BrevoKeyParam names the SSM SecureString holding the Brevo API key, and MailFrom is
	// the Brevo-verified sender (TPASS-125). Either empty: no email is sent, and only
	// reserved .test addresses get codes (through the test inbox).
	BrevoKeyParam string `json:"brevoKeyParam"`
	MailFrom      string `json:"mailFrom"`
	// TurnstileSecretParam names the SSM SecureString holding the Cloudflare Turnstile secret
	// key that the pre-authentication trigger checks tokens with (TLP-005). Empty: no
	// sign-in that needs a human check can pass.
	TurnstileSecretParam string `json:"turnstileSecretParam"`
	// TestInbox turns on GET /test-inbox for .test addresses, for the e2e tests. Dev only.
	TestInbox bool `json:"testInbox"`
	// ResetWait shortens the 72-hour wait of a timed reset (TLP-008), for example "2m". It is
	// used only with the test inbox (dev); production always waits 72 hours.
	ResetWait string `json:"resetWait,omitempty"`
}

func loadEnvConfig(scope constructs.Construct, env string) EnvConfig {
	raw, err := json.Marshal(scope.Node().TryGetContext(jsii.String("tlpass")))
	if err != nil {
		panic(err)
	}

	var all map[string]EnvConfig
	if err := json.Unmarshal(raw, &all); err != nil {
		panic(fmt.Sprintf("cdk.json context tlpass is invalid: %v", err))
	}

	cfg, ok := all[env]
	if !ok {
		panic(fmt.Sprintf("cdk.json context tlpass.%s is missing", env))
	}
	return cfg
}
