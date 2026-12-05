export const release = (severity: string) => ({
  Version: '0.2.1',
  Date: '2026-12-01T00:00:00Z',
  Channel: 'stable',
  Kind: 'patch',
  Security: { Severity: severity, Advisories: ['GHSA-2222-3333-4444'] },
  Contract: false,
  Notes: { Ar: 'ملاحظات النسخة', En: 'release notes' },
  Actions: [],
  Image: { Repository: 'ghcr.io/khaymah/dhow', IndexDigest: `sha256:${'a'.repeat(64)}` },
});

export const apply = (overrides: Record<string, unknown> = {}) => ({
  Mode: 'manual',
  State: 'idle',
  Step: '',
  Code: '',
  DatabaseRestored: false,
  Commands: [],
  RollbackCommand: 'sudo dhow-server update rollback',
  ...overrides,
});

export const status = (overrides: Record<string, unknown> = {}) => ({
  Enabled: true,
  Policy: 'all',
  EffectivePolicy: 'notify',
  Window: '',
  Channel: 'stable',
  Mirror: false,
  Proxy: false,
  CurrentVersion: '0.2.0',
  Available: true,
  Stale: false,
  Expired: false,
  ClockSkewed: false,
  ClockSkewSeconds: 0,
  CheckedAt: '2026-12-02T10:00:00Z',
  NextCheckAt: '2026-12-02T16:00:00Z',
  Latest: release('high'),
  Apply: apply(),
  ...overrides,
});

export const MFA_ON = { Success: true, Data: { Enabled: true, TotpEnabled: true, RecoveryCodesRemaining: 8, PasskeyCount: 0 } };
