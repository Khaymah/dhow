import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';

import { useApiErrorText } from '@/Core/Hooks/useApiErrorText';
import { AuthPage } from '@/Core/Ui/AuthPage';
import { Button } from '@/Core/Ui/Button';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { Skeleton } from '@/Core/Ui/Skeleton';
import { useT } from '@/I18n/useT';
import { completeGitLab, repositoryKey } from '@/Modules/Projects/Api/ProjectsApi';
import { gitLabCallbackOf, takeGitLabFlow } from '@/Modules/Projects/Types/GitLabFlow';

export interface IGitLabCallbackPageProps {
  search: string;
  onDone: (projectId: string) => void;
  onBack: (projectId: string | null) => void;
}

interface IFirst {
  Project: string | null;
  Message: string | null;
  Body: { OrganizationId: string; ProjectId: string; State: string; Code: string } | null;
}

export const GitLabCallbackPage = ({ search, onDone, onBack }: IGitLabCallbackPageProps) => {
  const t = useT();
  const client = useQueryClient();
  const errorText = useApiErrorText();
  const [First] = useState<IFirst>(() => {
    const target = takeGitLabFlow();
    const callback = gitLabCallbackOf(search);
    window.history.replaceState(window.history.state, '', window.location.pathname);
    const project = target?.ProjectId ?? null;
    if (callback.Error !== '') return { Project: project, Message: t('gitlab.callback.cancelled'), Body: null };
    if (target === null || callback.Code === '' || callback.State === '') return { Project: project, Message: t('gitlab.callback.missing'), Body: null };
    return { Project: project, Message: null, Body: { ...target, State: callback.State, Code: callback.Code } };
  });
  const [Failure, setFailure] = useState<string | null>(First.Message);
  const Started = useRef(false);

  useEffect(() => {
    if (Started.current || First.Body === null) return;
    Started.current = true;
    const { OrganizationId, ProjectId, State, Code } = First.Body;
    completeGitLab(OrganizationId, ProjectId, State, Code).then(
      () => {
        void client.invalidateQueries({ queryKey: repositoryKey(OrganizationId, ProjectId) });
        onDone(ProjectId);
      },
      (error: unknown) => {
        setFailure(errorText(error));
      },
    );
  }, [First, client, errorText, onDone]);

  return (
    <AuthPage title={Failure === null ? t('gitlab.callback.title') : t('gitlab.callback.failed')} lead={Failure === null ? t('gitlab.callback.lead') : undefined}>
      {Failure === null ? (
        <div role="status" aria-live="polite">
          <Skeleton label={t('gitlab.callback.busy')} lines={2} />
        </div>
      ) : (
        <>
          <InlineAlert accent="failed" title={Failure} />
          <Button
            variant="primary"
            iconStart="back"
            className="w-full"
            onClick={() => {
              onBack(First.Project);
            }}
          >
            {t('gitlab.callback.back')}
          </Button>
        </>
      )}
    </AuthPage>
  );
};
