import { Badge } from '@/Core/Ui/Badge';
import { Card } from '@/Core/Ui/Card';
import { Row, Rows } from '@/Core/Ui/Row';
import { useI18n } from '@/I18n/useI18n';
import { useT } from '@/I18n/useT';
import type { TUpdateRelease, TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

const NO_SECURITY = 'none';

const LatestBadge = ({ status, security }: { status: TUpdateStatus; security: boolean }) => {
  const t = useT();
  if (!status.Available) {
    return (
      <Badge tone="ok" icon="check">
        {t('updates.version.upToDate')}
      </Badge>
    );
  }
  return (
    <Badge tone={security ? 'bad' : 'info'} icon={security ? 'alert' : 'check'}>
      {t(security ? 'updates.version.security' : 'updates.version.available')}
    </Badge>
  );
};

const LatestRow = ({ status, latest }: { status: TUpdateStatus; latest: TUpdateRelease }) => {
  const t = useT();
  const { Locale } = useI18n();
  const security = latest.Security.Severity !== NO_SECURITY;

  return (
    <>
      <Row
        title={t('updates.version.latest')}
        sub={Locale === 'ar' ? latest.Notes.Ar : latest.Notes.En}
        end={
          <>
            <bdi dir="ltr" className="font-mono">
              {latest.Version}
            </bdi>
            <LatestBadge status={status} security={security} />
          </>
        }
      />
      {security ? (
        <Row
          title={t('updates.version.severity')}
          sub={latest.Security.Advisories.join(' · ')}
          end={<Badge tone="bad">{t(`updates.severity.${latest.Security.Severity}`)}</Badge>}
        />
      ) : null}
    </>
  );
};

export const UpdateVersionCard = ({ status }: { status: TUpdateStatus }) => {
  const t = useT();

  return (
    <Card title={t('updates.version.title')} icon="layers">
      <Rows label={t('updates.version.title')}>
        <Row
          title={t('updates.version.current')}
          end={
            <bdi dir="ltr" className="font-mono">
              {status.CurrentVersion}
            </bdi>
          }
        />
        {status.Latest === undefined ? (
          <Row title={t('updates.version.latest')} end={<Badge tone="mute">{t('updates.version.unknown')}</Badge>} />
        ) : (
          <LatestRow status={status} latest={status.Latest} />
        )}
      </Rows>
    </Card>
  );
};
