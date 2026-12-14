import { screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { envelope, notFound, stubFetch } from '@/Core/Testing/Fetch';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import { En } from '@/I18n/Locales/En';
import { KeyRotationNotice } from '@/Modules/System/Components/KeyRotationNotice';
import { KEY_ROTATION_SEEN_KEY } from '@/Modules/System/Hooks/useKeyRotationNotice';

const ROTATED_AT = '2026-12-10T08:00:00Z';
const LATER = '2026-12-14T09:30:00Z';

const keyring = (extra: Record<string, string>) => ({
  Success: true,
  Data: { Provider: 'file', ActiveVersion: 2, Versions: [], ToRewrap: 0, LoadedVersions: [2], ...extra },
});

const serve = (extra: Record<string, string>) =>
  stubFetch((request) => (new URL(request.url).pathname.endsWith('/system/keys') ? envelope(keyring(extra)) : notFound()));

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('KeyRotationNotice', () => {
  it('stays hidden when the keys were never rotated', async () => {
    const server = serve({});
    renderWithProviders(<KeyRotationNotice />);
    await waitFor(() => {
      expect(server.calls).toHaveLength(1);
    });
    expect(screen.queryByText(Ar['keys.rotated.title'])).not.toBeInTheDocument();
  });

  it('stays hidden for a user who may not read the keyring', async () => {
    const server = stubFetch(() => notFound());
    renderWithProviders(<KeyRotationNotice />);
    await waitFor(() => {
      expect(server.calls).toHaveLength(1);
    });
    expect(screen.queryByText(Ar['keys.rotated.title'])).not.toBeInTheDocument();
  });

  it('tells the owner to change the secrets and refresh the backup after a rotation', async () => {
    serve({ RotatedAt: ROTATED_AT });
    renderWithProviders(<KeyRotationNotice />);
    expect(await screen.findByText(Ar['keys.rotated.title'])).toBeInTheDocument();
    expect(screen.getByText(Ar['keys.rotated.body'])).toBeInTheDocument();
  });

  it('keeps the same words in English', () => {
    expect(En['keys.rotated.body']).toContain('Change the secret values');
    expect(En['keys.rotated.body']).toContain('new backup');
  });

  it('hides for good after it is dismissed, and returns after the next rotation', async () => {
    serve({ RotatedAt: ROTATED_AT });
    const first = renderWithProviders(<KeyRotationNotice />);
    const dismiss = await screen.findByRole('button', { name: Ar['keys.rotated.dismiss'] });
    await first.user.click(dismiss);
    await waitFor(() => {
      expect(screen.queryByText(Ar['keys.rotated.title'])).not.toBeInTheDocument();
    });
    expect(window.localStorage.getItem(KEY_ROTATION_SEEN_KEY)).toBe(ROTATED_AT);
    first.unmount();

    const again = renderWithProviders(<KeyRotationNotice />);
    await waitFor(() => {
      expect(window.localStorage.getItem(KEY_ROTATION_SEEN_KEY)).toBe(ROTATED_AT);
    });
    expect(screen.queryByText(Ar['keys.rotated.title'])).not.toBeInTheDocument();
    again.unmount();

    serve({ RotatedAt: LATER });
    renderWithProviders(<KeyRotationNotice />);
    expect(await screen.findByText(Ar['keys.rotated.title'])).toBeInTheDocument();
  });
});
