import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';

import { repositoryFixture } from '@/Core/Testing/ProjectsBackend';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import type { TRepository } from '@/Modules/Projects/Api/ProjectsApi';
import { RepositoryState } from '@/Modules/Projects/Components/RepositoryState';

const stateOf = (State: string) => ({ ...repositoryFixture(), State }) as unknown as TRepository;

describe('the repository state badge', () => {
  it('says when the GitHub connection is suspended or closed, and never calls it ready', () => {
    renderWithProviders(<RepositoryState repository={stateOf('connection_suspended')} />);
    expect(screen.getByText(Ar['repository.state.connection_suspended'])).toBeInTheDocument();
    expect(screen.queryByText(Ar['repository.state.ready'])).toBeNull();
  });

  it('marks a closed connection as a failure', () => {
    renderWithProviders(<RepositoryState repository={stateOf('connection_revoked')} />);
    expect(screen.getByText(Ar['repository.state.connection_revoked'])).toBeInTheDocument();
  });

  it('tells the user GitLab refused the status on a protected branch', () => {
    renderWithProviders(<RepositoryState repository={stateOf('gitlab_status_refused')} />);
    expect(screen.getByText(Ar['repository.state.gitlab_status_refused'])).toBeInTheDocument();
    expect(screen.queryByText(Ar['repository.state.ready'])).toBeNull();
  });
});
