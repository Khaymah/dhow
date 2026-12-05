import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { backendFailure } from '@/Core/Testing/Backend';
import { stubFetch } from '@/Core/Testing/Fetch';
import { ok, PROJECT_ID, repositoryFixture, WEBHOOK_SECRET } from '@/Core/Testing/ProjectsBackend';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import { GitLabConnect } from '@/Modules/Projects/Components/GitLabConnect';
import { takeGitLabFlow } from '@/Modules/Projects/Types/GitLabFlow';

const ORGANIZATION_ID = '0198a000-0000-7000-8000-000000000001';
const BASE = 'https://gitlab.example.com';
const AUTHORIZE = `${BASE}/oauth/authorize?client_id=x&state=y`;

interface IMount {
  choices?: { BaseUrl: string; RedirectUri: string }[];
  start?: () => Response;
}

const mount = ({ choices = [{ BaseUrl: BASE, RedirectUri: 'https://dhow.example.com/connect/gitlab/callback' }], start }: IMount = {}) => {
  const writes: { path: string; body: unknown }[] = [];
  stubFetch(async (request) => {
    const path = new URL(request.url).pathname;
    if (request.method === 'GET' && path.endsWith('/repository/gitlab/applications')) return ok(choices);
    const body: unknown = await request.json();
    writes.push({ path, body });
    if (path.endsWith('/gitlab/start')) return start ? start() : ok({ AuthorizeUrl: AUTHORIZE, ExpiresAt: '2026-12-03T12:00:00Z' });
    if (path.endsWith('/gitlab/manual')) return ok({ Repository: repositoryFixture({ Provider: 'gitlab' }), WebhookSecret: WEBHOOK_SECRET }, 201);
    return backendFailure('NOT_FOUND', 'x', 404);
  });
  const onLinked = vi.fn();
  const onRedirect = vi.fn();
  renderWithProviders(<GitLabConnect organizationId={ORGANIZATION_ID} projectId={PROJECT_ID} onLinked={onLinked} onRedirect={onRedirect} />);
  return { writes, onLinked, onRedirect };
};

afterEach(() => {
  window.sessionStorage.clear();
});

describe('connecting GitLab', () => {
  it('starts the sign-in with the chosen server and the project path, then opens the GitLab address', async () => {
    const user = userEvent.setup();
    const { writes, onRedirect } = mount();
    const base = await screen.findByLabelText(Ar['repository.gitlab.base']);
    await waitFor(() => {
      expect(base).toHaveValue(BASE);
    });
    await user.type(screen.getByLabelText(Ar['repository.gitlab.project']), 'group/name');
    await user.click(screen.getByRole('button', { name: Ar['repository.gitlab.signIn'] }));
    await waitFor(() => {
      expect(onRedirect).toHaveBeenCalledWith(AUTHORIZE);
    });
    expect(writes).toEqual([{ path: expect.stringContaining('/gitlab/start') as string, body: { BaseUrl: BASE, Project: 'group/name' } }]);
    expect(takeGitLabFlow()).toEqual({ OrganizationId: ORGANIZATION_ID, ProjectId: PROJECT_ID });
  });

  it('shows the answer of the server and opens nothing when the start is refused', async () => {
    const user = userEvent.setup();
    const { onRedirect } = mount({ start: () => backendFailure('GITLAB_APP_NOT_REGISTERED', 'no application', 422) });
    await waitFor(() => {
      expect(screen.getByLabelText(Ar['repository.gitlab.base'])).toHaveValue(BASE);
    });
    await user.type(screen.getByLabelText(Ar['repository.gitlab.project']), 'group/name');
    await user.click(screen.getByRole('button', { name: Ar['repository.gitlab.signIn'] }));
    expect(await screen.findByText(/no application|GITLAB_APP_NOT_REGISTERED/)).toBeInTheDocument();
    expect(onRedirect).not.toHaveBeenCalled();
    expect(takeGitLabFlow()).toBeNull();
  });

  it('links by hand and hands the secret that is shown once to the next step', async () => {
    const user = userEvent.setup();
    const { writes, onLinked } = mount();
    await waitFor(() => {
      expect(screen.getByLabelText(Ar['repository.gitlab.base'])).toHaveValue(BASE);
    });
    await user.type(screen.getByLabelText(Ar['repository.gitlab.project']), 'group/name');
    await user.click(screen.getByRole('button', { name: Ar['repository.gitlab.manual'] }));
    await waitFor(() => {
      expect(onLinked).toHaveBeenCalledTimes(1);
    });
    expect(writes[0]?.path).toContain('/gitlab/manual');
    expect(onLinked.mock.calls[0]?.[0]).toMatchObject({ WebhookSecret: WEBHOOK_SECRET });
  });

  it('says that no application is registered and keeps the sign-in off', async () => {
    mount({ choices: [] });
    expect(await screen.findByText(Ar['repository.gitlab.noApp'])).toBeInTheDocument();
    expect(screen.getByRole('button', { name: Ar['repository.gitlab.signIn'] })).toBeDisabled();
  });
});
