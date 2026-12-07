import { useApiErrorText } from '@/Core/Hooks/useApiErrorText';
import { Button } from '@/Core/Ui/Button';
import { CardStates, cardStateOf } from '@/Core/Ui/CardStates';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { useT } from '@/I18n/useT';
import { UpdateApplyCard } from '@/Modules/System/Components/UpdateApplyCard';
import { UpdateManualCard } from '@/Modules/System/Components/UpdateManualCard';
import { UpdateNotices } from '@/Modules/System/Components/UpdateNotices';
import { UpdatePolicyCard } from '@/Modules/System/Components/UpdatePolicyCard';
import { UpdateRollbackCard } from '@/Modules/System/Components/UpdateRollbackCard';
import { UpdateVersionCard } from '@/Modules/System/Components/UpdateVersionCard';
import { useCheckUpdates, useUpdates } from '@/Modules/System/Hooks/useUpdates';

export const UpdatesBody = ({ onOpenSettings }: { onOpenSettings: () => void }) => {
  const t = useT();
  const errorText = useApiErrorText();
  const query = useUpdates();
  const check = useCheckUpdates();
  const status = query.data;

  return (
    <div className="grid gap-block">
      <CardStates
        state={cardStateOf(query, false)}
        loadingLabel={t('updates.loading')}
        errorTitle={t('updates.error.load')}
        errorText={query.error ? errorText(query.error) : undefined}
        retryLabel={t('jobs.retry')}
        onRetry={() => {
          void query.refetch();
        }}
        emptyIcon="shield"
        emptyText={t('updates.loading')}
      >
        {status === undefined ? null : (
          <div className="grid gap-block">
            <UpdateNotices status={status} />
            <div className="flex flex-wrap items-center gap-3">
              <Button
                variant="primary"
                iconStart="download"
                disabled={!status.Enabled || check.isPending}
                onClick={() => {
                  check.mutate();
                }}
              >
                {t(check.isPending ? 'updates.check.running' : 'updates.check.now')}
              </Button>
              {check.error ? (
                <InlineAlert accent="failed" title={t('updates.check.failed')}>
                  {errorText(check.error)}
                </InlineAlert>
              ) : null}
            </div>
            <UpdateVersionCard status={status} />
            {status.Apply.Mode === 'native' ? <UpdateApplyCard status={status} /> : <UpdateManualCard status={status} />}
            {status.Apply.Mode === 'native' ? <UpdateRollbackCard apply={status.Apply} /> : null}
            <UpdatePolicyCard status={status} onOpenSettings={onOpenSettings} />
          </div>
        )}
      </CardStates>
    </div>
  );
};
