import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { envelope, stubFetch } from '@/Core/Testing/Fetch';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import { UpdatesBody } from '@/Modules/System/Components/UpdatesBody';

const release = (severity: string) => ({
  Version: '0.2.1',
  Date: '2026-12-01T00:00:00Z',
  Channel: 'stable',
  Kind: 'patch',
  Security: { Severity: severity, Advisories: ['GHSA-2222-3333-4444'] },
  Contract: false,
  Notes: { Ar: 'ملاحظات النسخة', En: 'release notes' },
  Actions: [],
});

const status = (overrides: Record<string, unknown> = {}) => ({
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
  ...overrides,
});

const open = () => renderWithProviders(<UpdatesBody onOpenSettings={vi.fn()} />);

describe('UpdatesBody', () => {
  it('shows the security release and says the server only notifies', async () => {
    stubFetch(() => envelope({ Success: true, Message: 'updates.loaded', Data: status() }));
    open();
    expect(await screen.findByText(Ar['updates.version.security'])).toBeInTheDocument();
    expect(screen.getByText('0.2.1')).toBeInTheDocument();
    expect(screen.getByText(Ar['updates.severity.high'])).toBeInTheDocument();
    expect(screen.getByText(Ar['updates.notice.notifyOnly'])).toBeInTheDocument();
    expect(screen.getByText(Ar['updates.policy.notifyOnly'])).toBeInTheDocument();
  });

  it('runs a check on request and shows the new answer', async () => {
    const user = userEvent.setup();
    const posts: string[] = [];
    stubFetch((request) => {
      if (request.method === 'POST') {
        posts.push(request.url);
        return envelope({ Success: true, Message: 'updates.checked', Data: status({ Latest: release('none'), Available: false }) });
      }
      return envelope({ Success: true, Message: 'updates.loaded', Data: status({ Latest: undefined, Available: false }) });
    });
    open();
    expect(await screen.findByText(Ar['updates.version.unknown'])).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: Ar['updates.check.now'] }));
    expect(await screen.findByText(Ar['updates.version.upToDate'])).toBeInTheDocument();
    expect(posts).toHaveLength(1);
    expect(posts[0]).toMatch(/\/system\/updates\/check$/);
  });

  it('disables the check button and says so when the check is off', async () => {
    stubFetch(() => envelope({ Success: true, Message: 'updates.loaded', Data: status({ Enabled: false, Latest: undefined, Available: false }) }));
    open();
    expect(await screen.findByText(Ar['updates.notice.off'])).toBeInTheDocument();
    expect(screen.getByRole('button', { name: Ar['updates.check.now'] })).toBeDisabled();
  });

  it('names the refusal and says the last verified data was kept', async () => {
    stubFetch(() => envelope({ Success: true, Message: 'updates.loaded', Data: status({ LastErrorCode: 'FEED_SIGNATURE_INVALID' }) }));
    open();
    expect(await screen.findByText(Ar['updates.error.FEED_SIGNATURE_INVALID'])).toBeInTheDocument();
    expect(screen.getByText(Ar['updates.error.kept'])).toBeInTheDocument();
    await waitFor(() => {
      expect(screen.getByText('0.2.1')).toBeInTheDocument();
    });
  });

  it('shows an error with a retry when the status cannot be read', async () => {
    stubFetch(() => envelope({ Success: false, Error: { Code: 'FORBIDDEN', Message: 'x' } }, 403));
    open();
    expect(await screen.findByText(Ar['updates.error.load'])).toBeInTheDocument();
  });
});
