#!/usr/bin/env bash
set -euo pipefail

repo_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_dir"

if [[ -n "${PNPM_BIN:-}" ]]; then
  pnpm_cmd=("$PNPM_BIN")
elif command -v pnpm >/dev/null 2>&1; then
  pnpm_cmd=(pnpm)
elif command -v corepack >/dev/null 2>&1; then
  pnpm_cmd=(corepack pnpm)
else
  echo "pnpm or corepack is required for frontend verification." >&2
  exit 1
fi

"${pnpm_cmd[@]}" --dir frontend run check:i18n
"${pnpm_cmd[@]}" --dir frontend run typecheck
"${pnpm_cmd[@]}" --dir frontend exec vitest run \
  src/api/__tests__/communityQRCodes.spec.ts \
  src/utils/__tests__/antiDistillLog.spec.ts \
  src/features/anti-distill/__tests__/form.spec.ts \
  src/features/anti-distill/__tests__/AntiDistillView.spec.ts \
  src/features/request-content/__tests__/RequestContentView.spec.ts \
  src/views/user/__tests__/RiskRequestsView.spec.ts \
  src/views/admin/__tests__/RiskControlView.spec.ts \
  src/components/account/__tests__/autoPauseProbe.spec.ts \
  src/api/__tests__/admin.autoGroups.spec.ts \
  src/views/admin/__tests__/AutoGroupsView.spec.ts \
  src/views/admin/__tests__/groupsOfficialPricing.spec.ts \
  src/api/__tests__/admin.paymentRechargeRisk.spec.ts \
  src/api/__tests__/playground.spec.ts \
  src/api/__tests__/url.spec.ts \
  src/utils/__tests__/playgroundId.spec.ts \
  src/utils/__tests__/playgroundIntent.spec.ts \
  src/utils/__tests__/playgroundImageCount.spec.ts \
  src/utils/__tests__/playgroundImageCache.spec.ts \
  src/utils/__tests__/playgroundPreferences.spec.ts \
  src/utils/__tests__/playgroundModel.spec.ts \
  src/utils/__tests__/playgroundArtifacts.spec.ts \
  src/views/user/__tests__/PlaygroundView.spec.ts \
  src/components/admin/payment/__tests__/PaymentRechargeRiskPanel.spec.ts \
  src/components/payment/__tests__/PaymentProviderDialog.spec.ts \
  src/components/payment/__tests__/providerConfig.spec.ts \
  src/components/playground/__tests__/WorkflowPlayground.spec.ts

if [[ -n "${GO_BIN:-}" ]]; then
  go_bin="$GO_BIN"
elif command -v go >/dev/null 2>&1; then
  go_bin="$(command -v go)"
else
  echo "Go is unavailable; set GO_BIN to a Go 1.27 binary." >&2
  exit 1
fi

(cd backend && "$go_bin" test ./internal/server/routes -run Playground)
(cd backend && "$go_bin" test ./internal/repository -run 'Test(PlaygroundImageBalance|CustomUpstreamMigrationUpgrade)WithPostgres')
(cd backend && "$go_bin" test ./internal/service -run 'PlaygroundImage|PlaygroundHoldSettlesResolvedOutputPrice|OpenAIImage.*(Attachment|DownloadURL|Bytes|Pointer)')
(cd backend && "$go_bin" test -tags unit ./internal/handler -run 'GrokPlaygroundImages|ReserveImageInflightBalance')
(cd backend && "$go_bin" test -tags unit ./internal/service -run 'CommunityQRCodes|ResolvePlaygroundKey')
(cd backend && "$go_bin" test -tags unit ./internal/pkg/apicompat ./internal/securityaudit ./internal/service ./internal/handler ./internal/server/middleware -run 'AgentMessage|AgentOrchestration|AgentWaitRoundTrip|Function(Call)?Output|AutoModelCatalog|AutoRouting.*(Model|Codex)|AutoModelDirectory|AutoCodexModelsManifest|WriteAutoModelDirectory|ResponsesBridgeReturnsAtMessageDelta|AutoRoutingPrepareRequestKey(ConcurrentModelsKeepGroupAndBillingRequestLocal|FailureDoesNotPoisonNextPlatform)|BindEffectiveGroupContextConcurrentRequestsKeepRoutingStateIsolated')
(cd backend && "$go_bin" test -tags unit ./internal/service -run 'ImageRateAlways|ImageCountOverridesChannelTokenPricing|ImageMultiplierIgnores|ChannelImageBillingUsesImageCount|ListPlazaGroups_GroupImagePrice|BatchImagePublicService_Submit|InflightEstimate_ImageUsesDedicatedGroupMultiplier|InflightEstimate_MediaKinds')
(cd backend && "$go_bin" test -tags unit ./internal/service ./internal/repository -run 'CNOfficial|OfficialPricingDocument|ImageCountBilling|BillableImageCount|DedicatedImage.*ImageMultiplier|MixedImagesPreserveCustomPerImageBilling|ChannelPerRequestContextTierUsesTokens')
(cd backend && "$go_bin" test -tags unit ./internal/payment/provider ./internal/pkg/ip)
(cd backend && "$go_bin" test -tags unit ./internal/service -run 'EasyPay|PaymentRechargeRisk|PaymentRisk|AuthIPRisk|CanonicalizeReturnURL|PaymentReturnURLDrops|BuildPaymentReturnURL')
(cd backend && "$go_bin" test -tags unit ./internal/handler ./internal/handler/admin ./internal/repository -run 'PaymentWebhook|PaymentRechargeRisk|ClientIP|EasyPayTransactionIdentity')
(cd backend && "$go_bin" test ./internal/service ./internal/repository ./internal/handler -run 'AntiDistill|RequestContent|ContentModerationLogWhere|CountFlaggedByUserSince|PromptAuditGatePrecedes')
