import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';

import { envelope, stubFetch } from '@/Core/Testing/Fetch';
import { GOOD_CODE } from '@/Core/Testing/MfaBackend';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import { UpdatesBody } from '@/Modules/System/Components/UpdatesBody';
import { apply, MFA_ON, status } from '@/Modules/System/Components/UpdatesFixtures';

const open = () => renderWithProviders(<UpdatesBody onOpenSettings={vi.fn()} />);

describe('UpdatesBody apply', () => {
  it('shows digest pinned compose commands and no button when the install is manual', async () => {
    stubFetch(() => envelope({ Success: true, Message: 'updates.loaded', Data: status() }));
    open();
    expect(await screen.findByText(Ar['updates.manual.title'])).toBeInTheDocument();
    expect(screen.getByText(`DHOW_IMAGE=ghcr.io/khaymah/dhow@sha256:${'a'.repeat(64)}`)).toBeInTheDocument();
    expect(screen.getByText('docker compose up -d')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: Ar['updates.apply.now'] })).not.toBeInTheDocument();
    expect(screen.queryByText(Ar['updates.rollback.title'])).not.toBeInTheDocument();
  });

  it('asks for the second factor and sends the apply request with the version it shows', async () => {
    const user = userEvent.setup();
    const posts: Request[] = [];
    stubFetch((request) => {
      const { pathname } = new URL(request.url);
      if (pathname.endsWith('/me/mfa')) return envelope(MFA_ON);
      if (request.method === 'POST') {
        posts.push(request.clone());
        return envelope({ Success: true, Message: 'updates.applyRequested', Data: status({ Apply: apply({ Mode: 'native', State: 'pending' }) }) });
      }
      return envelope({ Success: true, Message: 'updates.loaded', Data: status({ Apply: apply({ Mode: 'native' }) }) });
    });
    open();
    await user.click(await screen.findByRole('button', { name: Ar['updates.apply.now'] }));
    await user.type(await screen.findByLabelText(Ar['factor.method.totp']), GOOD_CODE);
    await user.click(screen.getByRole('button', { name: Ar['updates.apply.confirm'] }));
    expect(await screen.findByText(Ar['updates.apply.state.pending'])).toBeInTheDocument();
    expect(posts).toHaveLength(1);
    expect(new URL(posts[0]?.url ?? '').pathname).toMatch(/\/system\/updates\/apply$/);
    expect(await posts[0]?.json()).toEqual({ Version: '0.2.1', CurrentFactor: { Method: 'totp', Code: GOOD_CODE } });
  });

  it('shows the rollback command with a copy button, never a rollback button', async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue(undefined);
    stubFetch((request) => {
      const { pathname } = new URL(request.url);
      if (pathname.endsWith('/me/mfa')) return envelope(MFA_ON);
      return envelope({
        Success: true,
        Message: 'updates.loaded',
        Data: status({ Apply: apply({ Mode: 'native', State: 'succeeded', From: '0.2.0', To: '0.2.1', RollbackUntil: '2026-12-09T10:00:00Z' }) }),
      });
    });
    open();
    expect(await screen.findByText('sudo dhow-server update rollback')).toBeInTheDocument();
    expect(screen.getByText(Ar['updates.rollback.warning'])).toBeInTheDocument();
    await user.click(screen.getAllByRole('button', { name: Ar['updates.command.copy'] })[0] ?? document.body);
    expect(writeText).toHaveBeenCalledWith('sudo dhow-server update rollback');
    expect(screen.queryByRole('button', { name: /rollback/i })).not.toBeInTheDocument();
  });

  it('names a rollback and that the database was restored', async () => {
    stubFetch((request) => {
      const { pathname } = new URL(request.url);
      if (pathname.endsWith('/me/mfa')) return envelope(MFA_ON);
      return envelope({
        Success: true,
        Message: 'updates.loaded',
        Data: status({ Apply: apply({ Mode: 'native', State: 'rolled_back', Code: 'HEALTH_CHECK_FAILED', DatabaseRestored: true, From: '0.2.0', To: '0.2.1' }) }),
      });
    });
    open();
    expect(await screen.findByText(Ar['updates.apply.state.rolled_back'])).toBeInTheDocument();
    expect(screen.getByText('HEALTH_CHECK_FAILED')).toBeInTheDocument();
    expect(screen.getByText(Ar['updates.apply.restored'])).toBeInTheDocument();
  });
});
