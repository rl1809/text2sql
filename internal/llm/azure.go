package llm

import (
	"github.com/zendev-sh/goai/provider/azure"
)

type azureClient struct {
	*goaiClient
	deployment string
}

func NewAzureClient(apiKey, deployment, endpoint string) (Client, error) {
	if endpoint == "" {
		endpoint = "https://openai.azure.com"
	}
	lm := azure.Chat(deployment,
		azure.WithAPIKey(apiKey),
		azure.WithEndpoint(endpoint),
	)
	return &azureClient{
		goaiClient: &goaiClient{
			model:    deployment,
			provider: "azure",
			lm:       lm,
		},
		deployment: deployment,
	}, nil
}
