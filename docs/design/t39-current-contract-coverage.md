# Current contract validation map

> 이 문서의 epoch/token·same-ID takeover·unknown durable hold 설명은 당시 설계 기록이다. 현재 실행권·물리 점유·보존 전환은 [단일 실행·복구 계약](../execution-recovery-contract.md)을 따른다. 당시 receipt와 검증 기록은 현재 candidate의 통과 근거가 아니다.

The single-contract change is measured from
`578f89498821c4eccbc811f5470283cc5706ef24`. It includes the previously unreviewed
terminal repair and the user's development contract in AGENTS.md. The complete
candidate is reviewed as one delta. Final command results, tree identity and
independent review acquisition/adjudication are retained in the task handoff.

## Removed behavior

- Codex V1/V2 encoder/decoder/transport branches and fixture-only admission bypass.
- Empty/raw Tool-name encoding and policy-selected native-name translation.
- Empty-policy/legacy Body private replay and alternate private input ordering.
- Observed-percent versus local-reserve execution policies and compatibility fields.
- Text Tool-action loop, Chat Completions encoder/decoder, API-key executor,
  legacy success projection, Chat context and Chat budget/meter execution paths.
- Optional-field admission byte repair, legacy meter/checkpoint reconstruction
  and Studio schema 1-to-2 migration. Flow's initialization-only routine is named
  initializeSchema; it performs no migration.
- Credential SQL backfill, legacy default triggers, trigger-dropping migration
  and the untyped ReplaceCredential writer. Existing storage is validated without
  DDL; an old layout or installed compatibility trigger is rejected without repair.

Current schema initialization, format validation, execution IDs, epochs,
configuration CAS/digests, grant generations, external model/catalog identity and
immutable command replay remain. Invalid or incomplete current lineage is rejected
without rewriting stored data. The local reserve is system-computed and the wall allowance remains explicit; neither is a hidden step cap or remote output guarantee.

## Safety coverage retained under the current contract

| Behavior | Current tests |
| --- | --- |
| Count-unbounded progress and repetition guidance | TestAgentLoopProgressAndRestart completes 62 calls with both new and repeated material and checks replay fencing; TestCodexProgressGuidanceReachesWireAndRecovers checks actual guidance delivery and recovery; TestAgentProgressGuidancePreservesStopControls checks explicit budget/cancel; TestProgressTruncatedLeadingWhitespaceDoesNotRenew checks broker evidence |
| Checkpoint and approved successor | TestNativeBudgetExhaustionAndApprovedSuccessor; TestCodexBudgetPreparationRecoversCheckpointOnlyState; TestBudgetRequiresCompleteCurrentMeterLineage |
| Deadline, cancellation and unknown effects | TestOAuthElapsedTelemetryAndReopen; TestCodexPreparationConcurrentCancelRecovery; TestProductionBridgeSharedQuotaStopAndOriginalReceipt |
| Unknown usage/cost, strict caps and settlement | TestInvocationBudgetMeterHistory; TestInvocationUsageUnknownMetadataAndInclusion; TestOAuthBudgetAdmission; TestAgentLoopBudgetSettlementFailureKeepsFence; TestCodexPrivateResolverPreservesUnknownBudgetFence |
| Durable result failure and no-send recovery | TestCodexTerminalPersistenceFailureRemainsInterrupted; TestCodexPreparationPersistenceFailureRemainsInterrupted; TestCodexPreparationConcurrentCancelRecovery; TestCodexContextParkSettlementRecovery |
| Concurrent selection and actual reservation identity | TestSelectionConcurrentReplayAdvancesOnce; TestSelectionLoweredCapRejectsConcurrentAdmissions; TestProductionBridgeSharedQuotaStopAndOriginalReceipt |
| Tool authority and private/native provenance | TestCodexNativeNameResultMappingRejectsContradiction; TestPrivateReplayRejectsInventedSourcePositions; TestPrivateReplayRejectsInventedNativeIdentities; TestCodexPrivateResolverRejectsAnotherAccountAndRun |
| Compact terminal, optional metadata and contradictions | TestCodexAcceptsCompactCompleted; TestCodexTerminalStatusPresence; TestCodexTerminalReasonsAndSafeFieldObservations; TestCompactTerminalCannotCloseOpenItem; TestTerminalPrivateMirrorDoesNotReplaceDoneBytes |
| Normal Bridge Tool-to-final and resources | TestProductionNodeRunCompactPrivateTerminal; TestProductionNodeRunLocalReserveWithoutPercent; TestProductionBridgeOperatorAccountsAndReopen |
| Current-only execution/configuration/schema | TestCodexRejectsRetiredContractsBeforeAnyTransport; TestObservedRouteOptionsArePinnedAndDetached; TestManifestRejectsIncompatibleSchemaWithoutMutation |
| Current credential storage and unchanged incompatible data | TestCredentialSchemaRejectsOldLayoutWithoutMutation; TestCredentialSchemaRejectsInstalledCompatibilityTriggers; TestCredentialSchemaHasNoImplicitMetadata; TestCredentialWriteOnlyReopen; TestRevokedCredentialRequiresVerifiedReconnect |

These are current runtime tests, not a compatibility execution harness. Old
transport-specific tests were retired instead of keeping their production API
alive. Unrelated Flow crash tests and owner/Tool/process checks remain.

## Structural responsibility and operating boundary

Source encoding, terminal semantic comparison, safe diagnostics, owner-side private
resolution and persistence remain separate responsibilities. New terminal files
separate terminal decisions from mirror comparison/diagnostic representation.
Existing soft-size fixture functions remain cohesive setup or complete scenario
tests; the change adds no production hard-limit exception. Existing Flow/Studio
soft warnings are not new lifecycle owners or new production abstractions.

Current acceptance does not accumulate failed experiments from replaced contracts.
Original raw evidence remains tied to its original source. Three actual unsettled
external calls are separate operating state; this source repair does not open
their data directories, replay them, reset credentials or release their holds.
