import { formatDateTime } from '@/Core/Format/TimeFormat';
import { Card } from '@/Core/Ui/Card';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { useI18n } from '@/I18n/useI18n';
import { useT } from '@/I18n/useT';
import { UpdateCommand } from '@/Modules/System/Components/UpdateCommand';
import type { TUpdateApply } from '@/Modules/System/Types/SystemTypes';

export const UpdateRollbackCard = ({ apply }: { apply: TUpdateApply }) => {
  const t = useT();
  const { Locale } = useI18n();

  return (
    <Card title={t('updates.rollback.title')} icon="alert">
      <div className="grid gap-3 px-card py-3">
        <p className="m-0 text-body-sm text-secondary">{t('updates.rollback.body')}</p>
        <UpdateCommand command={apply.RollbackCommand} />
        {apply.RollbackUntil === undefined ? null : (
          <p className="m-0 text-body-sm text-tertiary">{t('updates.rollback.until', { date: formatDateTime(apply.RollbackUntil, Locale) })}</p>
        )}
        <InlineAlert accent="awaiting" title={t('updates.rollback.warning')}>
          {t('updates.rollback.warning.body')}
        </InlineAlert>
      </div>
    </Card>
  );
};
