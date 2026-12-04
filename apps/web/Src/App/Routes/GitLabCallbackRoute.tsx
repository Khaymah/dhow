import { useNavigate } from '@tanstack/react-router';
import { Suspense } from 'react';

import { PageLoading } from '@/App/Layout/PageStates';
import { lazyComponent } from '@/Core/Ui/LazyComponent';

const GitLabCallbackPage = lazyComponent(() =>
  import('@/Modules/Projects/Pages/GitLabCallbackPage').then((module) => module.GitLabCallbackPage),
);

export const preloadGitLabCallbackPage = (): void => {
  void GitLabCallbackPage.preload();
};

export const GitLabCallbackRoute = () => {
  const navigate = useNavigate();
  const search = window.location.search;

  return (
    <Suspense fallback={<PageLoading />}>
      <GitLabCallbackPage
        search={search}
        onDone={(projectId) => {
          void navigate({ to: '/projects/$projectId', params: { projectId }, search: {}, replace: true });
        }}
        onBack={(projectId) => {
          if (projectId === null) void navigate({ to: '/', replace: true });
          else void navigate({ to: '/projects/$projectId', params: { projectId }, search: {}, replace: true });
        }}
      />
    </Suspense>
  );
};
