package main

import "strings"

// Non-secret promo-api constants. Change here, then rebuild promo-api.
const (
	DefaultNamespace = "bte-gastown"
	DefaultRigName   = "promo-script-tool"
	// Rig metadata only — Polecats use skipGitInit and do not clone a git repo.
	DefaultRigGitURL = "file:///promo-tool"
	// Static promo pipeline workspace inside the polecat-agent image (writable copy on emptyDir).
	DefaultPromoWorkspacePath = "/workspace/promo-tool"
	DefaultGenAxisURL         = "https://gen-axis.pocketfm.com"
	GenAxisWebhookPath        = "/v1/bte/internal/webhook"
	// In-cluster promo-api URL used by Polecats for design-B handoff.
	DefaultPromoAPIURL = "http://promo-api.bte-gastown.svc:8080"
	// In-cluster Anthropic-compatible proxy → MadEye (our code, bte-promo-script/madeye-proxy).
	DefaultMadEyeProxyURL = "http://madeye-proxy.bte-gastown.svc:4000"
	// MadEye proxy constants (not K8s-injected — change here, redeploy madeye-proxy stack).
	DefaultMadEyeUserEmail = "priyanshu.rajput@pocketfm.com"
	DefaultProxyMasterKey  = "sk-local-madeye-proxy"

	// GenAxis webhook event types (body.type).
	GenAxisTypePromoStarted   = "PROMO_SCRIPT_STARTED"
	GenAxisTypePromoCompleted = "PROMO_SCRIPT_COMPLETED"

	annotationRequestID = "gastown.io/request-id"

	// S3 not wired yet — upload handler logs paths and returns these stub URLs.
	StubFileURLBase = "https://promo-stub.pocketfm.test/files"
)

func genAxisWebhookURL() string {
	return strings.TrimRight(DefaultGenAxisURL, "/") + GenAxisWebhookPath
}
