package main

import (
	"log"

	"github.com/jcastillo/gaz-mcp/platform/config"
	containerdi "github.com/jcastillo/gaz-mcp/platform/di"
	"github.com/jcastillo/gaz-mcp/platform/mcp/commands"
	"github.com/jcastillo/gaz-mcp/platform/openai"
	"github.com/jcastillo/gaz-mcp/shared/buildinfo"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	cfgRepo, err := config.New("gaz-mcp")
	if err != nil {
		return err
	}

	serviceCfg := cfgRepo.ServiceConfig()
	environments := cfgRepo.Environments()
	jenkinsEnvs := cfgRepo.JenkinsEnvironments()
	snapshotCfg := cfgRepo.SnapshotConfig()
	imageCfg := cfgRepo.ImageGenerationConfig()
	openaiRepo := openai.NewOpenAIRepository(cfgRepo.OpenAIProviderConfig(), nil)

	containerBuilder := containerdi.New(openaiRepo, "gaz-mcp", serviceCfg, environments, jenkinsEnvs, snapshotCfg, imageCfg, buildinfo.NormalizedVersion())
	container, err := containerBuilder.Build()
	if err != nil {
		return err
	}
	defer func() {
		if err := (*container).Delete(); err != nil {
			log.Printf("close resources: %v", err)
		}
	}()

	obj, err := (*container).SafeGet(commands.RootCommandLabel)
	if err != nil {
		return err
	}
	return obj.(commands.Runner).Execute()
}
