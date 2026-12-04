import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { useT } from '@/I18n/useT';
import type { TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

export const UpdateNotices = ({ status }: { status: TUpdateStatus }) => {
  const t = useT();
  if (!status.Enabled) {
    return <InlineAlert accent="awaiting" title={t('updates.notice.off')}>{t('updates.notice.off.body')}</InlineAlert>;
  }

  return (
    <div className="grid gap-3">
      {status.LastErrorCode === undefined ? null : (
        <InlineAlert accent="failed" title={t(`updates.error.${status.LastErrorCode}`)}>
          {t('updates.error.kept')}
        </InlineAlert>
      )}
      {status.Expired ? <InlineAlert accent="failed" title={t('updates.notice.expired')}>{t('updates.notice.expired.body')}</InlineAlert> : null}
      {status.Stale && !status.Expired ? (
        <InlineAlert accent="awaiting" title={t('updates.notice.stale')}>{t('updates.notice.stale.body')}</InlineAlert>
      ) : null}
      {status.ClockSkewed ? (
        <InlineAlert accent="awaiting" title={t('updates.notice.clock')}>
          {t('updates.notice.clock.body', { seconds: String(status.ClockSkewSeconds) })}
        </InlineAlert>
      ) : null}
      <InlineAlert accent="building" title={t('updates.notice.notifyOnly')}>{t('updates.notice.notifyOnly.body')}</InlineAlert>
    </div>
  );
};
