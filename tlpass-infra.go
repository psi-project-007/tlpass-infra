package main

import (
	"github.com/aws/aws-cdk-go/awscdk/v2"
	"github.com/aws/jsii-runtime-go"
)

func main() {
	defer jsii.Close()

	app := awscdk.NewApp(nil)
	for _, env := range []string{"dev", "prod"} {
		NewTlpassStack(app, env)
	}
	app.Synth(nil)
}
