import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { useApiErrorText } from '@/Core/Hooks/useApiErrorText';
import { Button } from '@/Core/Ui/Button';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { Input } from '@/Core/Ui/Input';
import { useT } from '@/I18n/useT';
import {
  gitLabChoicesKey,
  linkGitLabManually,
  listGitLabChoices,
  startGitLab,
  type TRepositoryWithSecret,
} from '@/Modules/Projects/Api/ProjectsApi';
import { HintedField } from '@/Modules/Projects/Components/HintedField';
import { rememberGitLabFlow } from '@/Modules/Projects/Types/GitLabFlow';

export interface IGitLabConnectProps {
  organizationId: string;
  projectId: string;
  onLinked: (result: TRepositoryWithSecret) => void;
  onRedirect?: (url: string) => void;
}

const EXAMPLES = { base: 'https://gitlab.example.com', project: 'group/name' };

const redirectTo = (url: string): void => {
  window.location.assign(url);
};

export const GitLabConnect = ({ organizationId, projectId, onLinked, onRedirect = redirectTo }: IGitLabConnectProps) => {
  const t = useT();
  const errorText = useApiErrorText();
  const choices = useQuery({
    queryKey: gitLabChoicesKey(organizationId, projectId),
    queryFn: () => listGitLabChoices(organizationId, projectId),
    retry: false,
  });
  const [Base, setBase] = useState('');
  const [Project, setProject] = useState('');
  const [ServerError, setServerError] = useState<string | null>(null);
  const [Busy, setBusy] = useState(false);
  const base = Base === '' ? (choices.data?.[0]?.BaseUrl ?? '') : Base;

  const Run = (action: () => Promise<void>) => {
    setServerError(null);
    setBusy(true);
    action()
      .catch((error: unknown) => {
        setServerError(errorText(error));
        setBusy(false);
      })
      .finally(() => undefined);
  };

  const HandleSignIn = () => {
    Run(async () => {
      const flow = await startGitLab(organizationId, projectId, { BaseUrl: base, Project });
      rememberGitLabFlow({ OrganizationId: organizationId, ProjectId: projectId });
      onRedirect(flow.AuthorizeUrl);
    });
  };

  const HandleManual = () => {
    Run(async () => {
      const result = await linkGitLabManually(organizationId, projectId, { BaseUrl: base, Project });
      setBusy(false);
      onLinked(result);
    });
  };

  const empty = choices.isSuccess && choices.data.length === 0;
  return (
    <div className="grid gap-5">
      <p className="m-0 text-body-sm text-secondary">{t('repository.gitlab.about')}</p>
      {empty ? <InlineAlert accent="awaiting" title={t('repository.gitlab.noApp')} /> : null}
      {ServerError === null ? null : <InlineAlert accent="failed" title={ServerError} />}
      <HintedField label={t('repository.gitlab.base')} hint={t('repository.gitlab.base.hint', { example: EXAMPLES.base, scheme: 'https://' })}>
        <Input
          dir="ltr"
          autoComplete="off"
          spellCheck={false}
          inputMode="url"
          value={base}
          disabled={Busy}
          onChange={(event) => {
            setBase(event.target.value);
          }}
        />
      </HintedField>
      <HintedField label={t('repository.gitlab.project')} hint={t('repository.gitlab.project.hint', { example: EXAMPLES.project })}>
        <Input
          dir="ltr"
          autoComplete="off"
          spellCheck={false}
          value={Project}
          disabled={Busy}
          onChange={(event) => {
            setProject(event.target.value);
          }}
        />
      </HintedField>
      <span className="flex flex-wrap gap-2">
        <Button variant="primary" iconStart="next" disabled={Busy || empty || base === '' || Project === ''} onClick={HandleSignIn}>
          {t('repository.gitlab.signIn')}
        </Button>
        <Button variant="secondary" disabled={Busy || base === '' || Project === ''} onClick={HandleManual}>
          {t('repository.gitlab.manual')}
        </Button>
      </span>
    </div>
  );
};
