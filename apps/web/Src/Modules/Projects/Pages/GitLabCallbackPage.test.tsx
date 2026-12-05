import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { backendFailure } from '@/Core/Testing/Backend';
import { stubFetch } from '@/Core/Testing/Fetch';
import { ok, PROJECT_ID, repositoryFixture } from '@/Core/Testing/ProjectsBackend';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import { GitLabCallbackPage } from '@/Modules/Projects/Pages/GitLabCallbackPage';
import { rememberGitLabFlow } from '@/Modules/Projects/Types/GitLabFlow';

const ORGANIZATION_ID = '0198a000-0000-7000-8000-000000000001';

const mount = (search: string, remember: boolean, answer: () => Response) => {
  if (remember) rememberGitLabFlow({ OrganizationId: ORGANIZATION_ID, ProjectId: PROJECT_ID });
  const writes: { path: string; body: unknown }[] = [];
  stubFetch(async (request) => {
    writes.push({ path: new URL(request.url).pathname, body: await request.json() });
    return answer();
  });
  const onDone = vi.fn();
  const onBack = vi.fn();
  renderWithProviders(<GitLabCallbackPage search={search} onDone={onDone} onBack={onBack} />);
  return { writes, onDone, onBack };
};

afterEach(() => {
  window.sessionStorage.clear();
});

describe('coming back from GitLab', () => {
  it('sends the state and the code once and opens the project', async () => {
    const { writes, onDone } = mount('?code=the-code&state=the-state', true, () => ok(repositoryFixture({ Provider: 'gitlab' }), 201));
    await waitFor(() => {
      expect(onDone).toHaveBeenCalledWith(PROJECT_ID);
    });
    expect(writes).toHaveLength(1);
    expect(writes[0]?.path).toContain(`/projects/${PROJECT_ID}/repository/gitlab/callback`);
    expect(writes[0]?.body).toEqual({ State: 'the-state', Code: 'the-code' });
    expect(window.sessionStorage.length).toBe(0);
  });

  it('removes the code and the state from the address bar before it sends them', async () => {
    window.history.replaceState(null, '', '/connect/gitlab/callback?code=the-code&state=the-state');
    const { onDone } = mount('?code=the-code&state=the-state', true, () => ok(repositoryFixture({ Provider: 'gitlab' }), 201));
    expect(window.location.search).toBe('');
    expect(window.location.href).not.toContain('the-code');
    await waitFor(() => {
      expect(onDone).toHaveBeenCalled();
    });
  });

  it('shows the refusal of the server and goes back to the project', async () => {
    const user = userEvent.setup();
    const { onDone, onBack } = mount('?code=c&state=s', true, () => backendFailure('GITLAB_FLOW_INVALID', 'the step is not valid', 400));
    expect(await screen.findByText(Ar['gitlab.callback.failed'])).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();
    await user.click(screen.getByRole('button', { name: Ar['gitlab.callback.back'] }));
    expect(onBack).toHaveBeenCalledWith(PROJECT_ID);
  });

  it.each([
    ['a link without a code', '?state=s', true, 'gitlab.callback.missing'],
    ['a link opened in another browser', '?code=c&state=s', false, 'gitlab.callback.missing'],
    ['a request GitLab cancelled', '?error=access_denied&state=s', true, 'gitlab.callback.cancelled'],
  ] as const)('sends nothing for %s', async (_name, search, remember, key) => {
    const { writes, onDone } = mount(search, remember, () => ok({}));
    expect(await screen.findByText(Ar[key])).toBeInTheDocument();
    expect(writes).toHaveLength(0);
    expect(onDone).not.toHaveBeenCalled();
  });
});
