import { Badge } from '@/Core/Ui/Badge';
import { Button } from '@/Core/Ui/Button';
import { Card } from '@/Core/Ui/Card';
import { Row, Rows } from '@/Core/Ui/Row';
import { useRelativeTime } from '@/Core/Hooks/useRelativeTime';
import { useT } from '@/I18n/useT';
import type { TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

export interface IUpdatePolicyCardProps {
  status: TUpdateStatus;
  onOpenSettings: () => void;
}

export const UpdatePolicyCard = ({ status, onOpenSettings }: IUpdatePolicyCardProps) => {
  const t = useT();
  const time = useRelativeTime();
  const stored = status.Policy !== status.EffectivePolicy;

  return (
    <Card
      title={t('updates.policy.title')}
      icon="settings"
      end={
        <Button size="sm" variant="ghost" onClick={onOpenSettings}>
          {t('updates.policy.change')}
        </Button>
      }
    >
      <Rows label={t('updates.policy.title')}>
        <Row
          title={t('updates.policy.check')}
          end={<Badge tone={status.Enabled ? 'ok' : 'mute'}>{t(status.Enabled ? 'settings.choice.on' : 'settings.choice.off')}</Badge>}
        />
        <Row
          title={t('updates.policy.saved')}
          sub={stored ? t('updates.policy.notifyOnly') : undefined}
          end={<Badge tone="mute">{t(`settings.updates.policy.${status.Policy}`)}</Badge>}
        />
        <Row
          title={t('updates.policy.window')}
          end={
            status.Window === '' ? (
              t('updates.policy.anytime')
            ) : (
              <bdi dir="ltr" className="font-mono">
                {status.Window}
              </bdi>
            )
          }
        />
        <Row title={t('updates.policy.channel')} end={t(`settings.updates.channel.${status.Channel}`)} />
        {status.CheckedAt === undefined ? null : <Row title={t('updates.policy.checkedAt')} end={time.full(status.CheckedAt)} />}
        {status.NextCheckAt === undefined || !status.Enabled ? null : (
          <Row title={t('updates.policy.nextCheckAt')} end={time.full(status.NextCheckAt)} />
        )}
        {status.Mirror ? <Row title={t('updates.policy.mirror')} sub={t('updates.policy.mirror.sub')} /> : null}
        {status.Proxy ? <Row title={t('updates.policy.proxy')} sub={t('updates.policy.proxy.sub')} /> : null}
      </Rows>
    </Card>
  );
};
