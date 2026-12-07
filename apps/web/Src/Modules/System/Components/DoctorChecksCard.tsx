import { useId } from 'react';

import { docsUrl } from '@/Core/Help/DocsUrl';
import { Badge, type TBadgeTone } from '@/Core/Ui/Badge';
import { Card } from '@/Core/Ui/Card';
import { ErrorHelp } from '@/Core/Ui/ErrorHelp';
import type { TIconName } from '@/Core/Ui/Icons';
import { Row, Rows } from '@/Core/Ui/Row';
import { useI18n } from '@/I18n/useI18n';
import { useT } from '@/I18n/useT';
import type { TDoctorCheck, TDoctorStatus } from '@/Modules/System/Types/SystemTypes';

const TONES: Record<TDoctorStatus, TBadgeTone> = { ok: 'ok', info: 'info', warn: 'warn', fail: 'bad' };
const ICONS: Record<TDoctorStatus, TIconName> = { ok: 'check', info: 'info', warn: 'alert', fail: 'alert' };

export const DoctorBadge = ({ status }: { status: TDoctorStatus }) => {
  const t = useT();

  return (
    <Badge tone={TONES[status]} icon={ICONS[status]}>
      {t(`about.status.${status}`)}
    </Badge>
  );
};

const DoctorCheckRow = ({ check }: { check: TDoctorCheck }) => {
  const { Locale } = useI18n();
  const fixId = useId();
  const fix = check.Fix ?? '';
  const helpHref = check.DocsPath === undefined ? null : docsUrl(check.DocsPath, Locale);

  return (
    <Row
      title={check.Title}
      sub={fix === '' && helpHref === null ? undefined : <ErrorHelp fix={fix} helpHref={helpHref} fixId={fixId} />}
      end={<DoctorBadge status={check.Status} />}
    />
  );
};

export const DoctorChecksCard = ({ checks }: { checks: TDoctorCheck[] }) => {
  const t = useT();

  return (
    <Card title={t('about.checks.title')} icon="server">
      <Rows label={t('about.checks.title')}>
        {checks.map((check) => (
          <DoctorCheckRow key={check.Code} check={check} />
        ))}
      </Rows>
      <p className="m-0 border-t border-line px-card py-3 text-body-sm text-secondary">{t('about.checks.hostNote')}</p>
    </Card>
  );
};
