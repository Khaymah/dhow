package eventbus

import (
	"github.com/google/uuid"

	sqlc "github.com/Khaymah/dhow/apps/server/internal/Database/Sqlc"
)

const (
	SystemInstanceSetupCompleted = "system.instance.setupCompleted"
	SystemSettingsChanged        = "system.settings.changed"
	SystemKeysActivated          = "system.keys.activated"
	SystemKeysExported           = "system.keys.exported"
	SystemKeysDiscarded          = "system.keys.discarded"
	SystemKeysRekeyed            = "system.keys.rekeyed"
	SystemKeysRekeyStarted       = "system.keys.rekey_started"
	SystemKeysRekeyFailed        = "system.keys.rekey_failed"
	SystemUpdatesAvailable       = "system.updates.available"
	SystemUpdatesCheckRequested  = "system.updates.check_requested"
	SystemUpdatesCheckFailed     = "system.updates.check_failed"
	SystemUpdatesStateReset      = "system.updates.state_reset"
	SystemUpdatesApplyRequested  = "system.updates.apply_requested"
	SystemUpdatesApplied         = "system.updates.applied"
	SystemUpdatesFailed          = "system.updates.failed"
	SystemUpdatesRolledBack      = "system.updates.rolled_back"
	SystemUpdatesNeedsAttention  = "system.updates.needs_attention"

	IdentityOrganizationUpdated = "identity.organization.updated"

	IdentityOrganizationCreated  = "identity.organization.created"
	IdentityOwnershipTransferred = "identity.organization.ownership_transferred"
	IdentitySecondFactorChanged  = "identity.organization.second_factor_changed"
	IdentityMemberLeft           = "identity.member.left"
	IdentityMemberRoleChanged    = "identity.member.role_changed"
	IdentityMemberRemoved        = "identity.member.removed"
	IdentityMemberMfaReset       = "identity.member.mfa_reset"
	IdentityTeamCreated          = "identity.team.created"
	IdentityTeamUpdated          = "identity.team.updated"
	IdentityTeamDeleted          = "identity.team.deleted"
	IdentityTeamMemberAdded      = "identity.team.member_added"
	IdentityTeamMemberRemoved    = "identity.team.member_removed"
	IdentityRoleBindingAdded     = "identity.team.role_binding_added"
	IdentityRoleBindingChanged   = "identity.team.role_binding_changed"
	IdentityRoleBindingRemoved   = "identity.team.role_binding_removed"
	IdentityInvitationCreated    = "identity.invitation.created"
	IdentityInvitationResent     = "identity.invitation.resent"
	IdentityInvitationRevoked    = "identity.invitation.revoked"
	IdentityInvitationAccepted   = "identity.invitation.accepted"

	AuthLogin                 = "auth.login"
	AuthLoginFailed           = "auth.login_failed"
	AuthLogout                = "auth.logout"
	AuthPasswordChanged       = "auth.password_changed"
	AuthSessionRevoked        = "auth.session_revoked"
	AuthSessionsRevokedOthers = "auth.sessions_revoked_others"

	AuthMfaPending                = "auth.mfa_pending"
	AuthMfaFailed                 = "auth.mfa_failed"
	AuthRecoveryCodeUsed          = "auth.recovery_code_used"
	AuthTotpEnabled               = "auth.totp_enabled"
	AuthTotpDisabled              = "auth.totp_disabled"
	AuthRecoveryCodesRegenerated  = "auth.recovery_codes_regenerated"
	AuthPasskeyAdded              = "auth.passkey_added"                //nolint:gosec // An audit action name, not a credential.
	AuthPasskeyRenamed            = "auth.passkey_renamed"              //nolint:gosec // An audit action name, not a credential.
	AuthPasskeyRemoved            = "auth.passkey_removed"              //nolint:gosec // An audit action name, not a credential.
	AuthPasskeySignCountRegressed = "auth.passkey_sign_count_regressed" //nolint:gosec // An audit action name, not a credential.

	AuthOidcLoginFailed  = "auth.oidc_login_failed"
	AuthIdentityLinked   = "auth.identity_linked"
	AuthIdentityUnlinked = "auth.identity_unlinked"
	AuthApiTokenCreated  = "auth.api_token_created" //nolint:gosec // An audit action name, not a credential.
	AuthApiTokenRevoked  = "auth.api_token_revoked" //nolint:gosec // An audit action name, not a credential.

	APIDeprecatedUsed = "api.deprecated_used"

	RunnerRegistered               = "runner.registered"
	RunnerUpdated                  = "runner.updated"
	RunnerRevoked                  = "runner.revoked"
	RunnerDisabledCloneSuspected   = "runner.disabled_clone_suspected"
	RunnerKeysRotated              = "runner.keys_rotated"
	RunnerRegistrationTokenCreated = "runner.registration_token_created"
	RunnerRegistrationTokenRevoked = "runner.registration_token_revoked"

	JobCreated          = "job.created"
	JobCancelRequested  = "job.cancel_requested"
	JobSecretsDelivered = "job.secrets_delivered"

	ProjectCreated  = "project.created"
	ProjectUpdated  = "project.updated"
	ProjectArchived = "project.archived"

	ProjectRepositoryLinked        = "project.repository_linked"
	ProjectRepositoryUpdated       = "project.repository_updated"
	ProjectHostKeyConfirmed        = "project.host_key_confirmed"
	ProjectDeployKeyRotated        = "project.deploy_key_rotated"
	ProjectDeployKeyConfirmed      = "project.deploy_key_confirmed"
	ProjectWebhookSecretRotated    = "project.webhook_secret_rotated"
	ProjectRepositoryUnlinked      = "project.repository_unlinked"
	ProjectGitConnectionCreated    = "project.git_connection_created"
	ProjectGitConnectionClosed     = "project.git_connection_closed"
	ProjectRepositoryAccessLost    = "project.repository_token_lost"
	ProjectRepositoryNoRenewal     = "project.repository_token_renewal_unsupported"
	ProjectRepositoryStatusRefused = "project.repository_status_refused"

	RunCreated         = "project.run_created"
	RunStarted         = "project.run_started"
	RunCancelRequested = "project.run_cancel_requested"
	RunRerunRequested  = "project.run_rerun_requested"
	RunApproved        = "project.run_approved"

	EnvironmentCreated  = "environment.created"
	EnvironmentUpdated  = "environment.updated"
	EnvironmentRemoved  = "environment.removed"
	EnvironmentPaused   = "environment.paused"
	EnvironmentResumed  = "environment.resumed"
	EnvironmentBypassed = "environment.bypassed"

	TargetCreated          = "target.created"
	TargetUpdated          = "target.updated"
	TargetRemoved          = "target.removed"
	TargetKeyGenerated     = "target.key_generated"
	TargetHostAdded        = "target.host_added"
	TargetHostUpdated      = "target.host_updated"
	TargetHostRemoved      = "target.host_removed"
	TargetHostKeyFetched   = "target.host_key_fetched"
	TargetHostKeyConfirmed = "target.host_key_confirmed"

	DeploymentApprovalRequested = "deployment.approval_requested"
	DeploymentApprovalExpired   = "deployment.approval_expired"
	DeploymentApproved          = "deployment.approved"
	DeploymentRejected          = "deployment.rejected"
	DeploymentStarted           = "deployment.started"
	DeploymentFinished          = "deployment.finished"

	DeploymentReleaseStarted        = "deployment.release_started"
	DeploymentReleaseSwitched       = "deployment.release_switched"
	DeploymentReleaseSucceeded      = "deployment.release_succeeded"
	DeploymentReleaseRolledBack     = "deployment.release_rolled_back"
	DeploymentReleaseRollbackFailed = "deployment.release_rollback_failed"
	DeploymentReleaseUnknown        = "deployment.release_unknown"
	DeploymentReleaseRepaired       = "deployment.release_repaired"
	DeploymentTargetChecked         = "deployment.target_checked"
	DeploymentTargetCheckRequested  = "deployment.target_check_requested"
	DeploymentRollbackRequested     = "deployment.rollback_requested"

	SecretCreated             = "secret.created"
	SecretUpdated             = "secret.updated"
	SecretVersionRestored     = "secret.version_restored"
	SecretRemoved             = "secret.removed"
	VariableCreated           = "variable.created"
	VariableUpdated           = "variable.updated"
	VariableRemoved           = "variable.removed"
	RegistryCredentialCreated = "registry_credential.created" //nolint:gosec // An audit action name, not a credential.
	RegistryCredentialUpdated = "registry_credential.updated" //nolint:gosec // An audit action name, not a credential.
	RegistryCredentialRemoved = "registry_credential.removed" //nolint:gosec // An audit action name, not a credential.

	IngestTokenCreated = "ingest_token.created" //nolint:gosec // An audit action name, not a credential.
	IngestTokenRevoked = "ingest_token.revoked" //nolint:gosec // An audit action name, not a credential.

	ArtifactIngested        = "artifact.ingested"
	IngestRejected          = "ingest.rejected"
	IngestReachAcknowledged = "ingest_token.reach_acknowledged"

	NotificationChannelCreated  = "notification.channel_created"
	NotificationChannelUpdated  = "notification.channel_updated"
	NotificationChannelRemoved  = "notification.channel_removed"
	NotificationChannelDisabled = "notification.channel_disabled"
	NotificationRuleUpdated     = "notification.rule_updated"
	NotificationTestSent        = "notification.test_sent"
	NotificationSignatureTested = "notification.signature_tested"
	NotificationInboxChanged    = "notification.inbox_changed"

	RunFinished = "project.run_finished"
)

//nolint:funlen // A flat list of event names.
func AuditedEvents() []string {
	return []string{
		SystemInstanceSetupCompleted,
		SystemSettingsChanged,
		SystemKeysActivated,
		SystemKeysExported,
		SystemKeysDiscarded,
		SystemKeysRekeyed,
		SystemKeysRekeyStarted,
		SystemKeysRekeyFailed,
		SystemUpdatesAvailable,
		SystemUpdatesCheckRequested,
		SystemUpdatesCheckFailed,
		SystemUpdatesStateReset,
		SystemUpdatesApplyRequested,
		SystemUpdatesApplied,
		SystemUpdatesFailed,
		SystemUpdatesRolledBack,
		SystemUpdatesNeedsAttention,
		IdentityOrganizationUpdated,
		IdentityOrganizationCreated,
		IdentityOwnershipTransferred,
		IdentitySecondFactorChanged,
		IdentityMemberLeft,
		IdentityMemberRoleChanged,
		IdentityMemberRemoved,
		IdentityMemberMfaReset,
		IdentityTeamCreated,
		IdentityTeamUpdated,
		IdentityTeamDeleted,
		IdentityTeamMemberAdded,
		IdentityTeamMemberRemoved,
		IdentityRoleBindingAdded,
		IdentityRoleBindingChanged,
		IdentityRoleBindingRemoved,
		IdentityInvitationCreated,
		IdentityInvitationResent,
		IdentityInvitationRevoked,
		IdentityInvitationAccepted,
		AuthLogin,
		AuthLoginFailed,
		AuthLogout,
		AuthPasswordChanged,
		AuthSessionRevoked,
		AuthSessionsRevokedOthers,
		AuthMfaPending,
		AuthMfaFailed,
		AuthRecoveryCodeUsed,
		AuthTotpEnabled,
		AuthTotpDisabled,
		AuthRecoveryCodesRegenerated,
		AuthPasskeyAdded,
		AuthPasskeyRenamed,
		AuthPasskeyRemoved,
		AuthPasskeySignCountRegressed,
		AuthOidcLoginFailed,
		AuthIdentityLinked,
		AuthIdentityUnlinked,
		AuthApiTokenCreated,
		AuthApiTokenRevoked,
		APIDeprecatedUsed,
		RunnerRegistered,
		RunnerUpdated,
		RunnerRevoked,
		RunnerDisabledCloneSuspected,
		RunnerKeysRotated,
		RunnerRegistrationTokenCreated,
		RunnerRegistrationTokenRevoked,
		JobCreated,
		JobCancelRequested,
		ProjectCreated,
		ProjectUpdated,
		ProjectArchived,
		ProjectRepositoryLinked,
		ProjectRepositoryUpdated,
		ProjectHostKeyConfirmed,
		ProjectDeployKeyRotated,
		ProjectDeployKeyConfirmed,
		ProjectWebhookSecretRotated,
		ProjectRepositoryUnlinked,
		ProjectGitConnectionCreated,
		ProjectGitConnectionClosed,
		ProjectRepositoryAccessLost,
		ProjectRepositoryNoRenewal,
		ProjectRepositoryStatusRefused,
		RunCreated,
		RunStarted,
		RunCancelRequested,
		RunRerunRequested,
		RunApproved,
		EnvironmentCreated,
		EnvironmentUpdated,
		EnvironmentRemoved,
		EnvironmentPaused,
		EnvironmentResumed,
		EnvironmentBypassed,
		TargetCreated, TargetUpdated, TargetRemoved, TargetKeyGenerated,
		TargetHostAdded, TargetHostUpdated, TargetHostRemoved, TargetHostKeyFetched, TargetHostKeyConfirmed,
		DeploymentApprovalRequested, DeploymentApprovalExpired, DeploymentApproved, DeploymentRejected, DeploymentStarted, DeploymentFinished,
		DeploymentReleaseStarted, DeploymentReleaseSwitched, DeploymentReleaseSucceeded,
		DeploymentReleaseRolledBack, DeploymentReleaseRollbackFailed, DeploymentReleaseUnknown,
		DeploymentReleaseRepaired, DeploymentTargetChecked, DeploymentTargetCheckRequested, DeploymentRollbackRequested,
		SecretCreated,
		SecretUpdated,
		SecretVersionRestored,
		SecretRemoved,
		VariableCreated,
		VariableUpdated,
		VariableRemoved,
		RegistryCredentialCreated,
		RegistryCredentialUpdated,
		RegistryCredentialRemoved,
		IngestTokenCreated,
		IngestTokenRevoked,
		IngestReachAcknowledged,
		ArtifactIngested,
		IngestRejected,
		JobSecretsDelivered,
		NotificationChannelCreated, NotificationChannelUpdated, NotificationChannelRemoved, NotificationChannelDisabled,
		NotificationRuleUpdated, NotificationTestSent, NotificationSignatureTested,
	}
}

const (
	SeverityKey  = "Severity"
	SeverityHigh = "high"
)

type Audited struct {
	OrganizationIDs []uuid.UUID
	ActorUserID     *uuid.UUID
	TargetType      string
	TargetID        string
	IP              string
	Data            map[string]string
	Tx              *sqlc.Queries
}
