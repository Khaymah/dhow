import { useNavigate } from '@tanstack/react-router';

import { Page } from '@/App/Layout/Page';
import { useT } from '@/I18n/useT';
import { UpdatesBody } from '@/Modules/System/Components/UpdatesBody';

export const SystemUpdatesPage = () => {
  const t = useT();
  const navigate = useNavigate();

  return (
    <Page title={t('shell.nav.systemUpdates')} lead={t('updates.lead')}>
      <UpdatesBody
        onOpenSettings={() => {
          void navigate({ to: '/system/settings', hash: 'updates' });
        }}
      />
    </Page>
  );
};
