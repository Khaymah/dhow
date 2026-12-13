import { Badge } from '@/Core/Ui/Badge';
import { useT } from '@/I18n/useT';
import type { TRepository } from '@/Modules/Projects/Api/ProjectsApi';

export const RepositoryState = ({ repository }: { repository: TRepository }) => {
  const t = useT();
  if (repository.State === 'host_key_unconfirmed') {
    return (
      <Badge tone="warn" icon="alert">
        {t('repository.state.host_key_unconfirmed')}
      </Badge>
    );
  }
  if (repository.State === 'connection_suspended') {
    return (
      <Badge tone="warn" icon="alert">
        {t('repository.state.connection_suspended')}
      </Badge>
    );
  }
  if (repository.State === 'connection_revoked') {
    return (
      <Badge tone="bad" icon="alert">
        {t('repository.state.connection_revoked')}
      </Badge>
    );
  }
  if (repository.State === 'gitlab_token_lost') {
    return (
      <Badge tone="warn" icon="alert">
        {t('repository.state.gitlab_token_lost')}
      </Badge>
    );
  }
  if (repository.State === 'gitlab_token_renewal_unsupported') {
    return (
      <Badge tone="warn" icon="alert">
        {t('repository.state.gitlab_token_renewal_unsupported')}
      </Badge>
    );
  }
  if (repository.State === 'gitlab_status_refused') {
    return (
      <Badge tone="warn" icon="alert">
        {t('repository.state.gitlab_status_refused')}
      </Badge>
    );
  }
  if (repository.LastDeliveryAt === undefined) {
    return (
      <Badge tone="queue" icon="queue">
        {t('repository.state.waiting')}
      </Badge>
    );
  }
  return (
    <Badge tone="ok" icon="check">
      {t('repository.state.ready')}
    </Badge>
  );
};
