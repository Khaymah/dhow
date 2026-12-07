import { useState } from 'react';

import type { TCurrentFactor } from '@/Core/Auth/Factor';
import { useFactorMethods, useMfaStatus } from '@/Core/Auth/useMfaStatus';
import { useFactorAction } from '@/Core/Hooks/useFactorAction';
import { Badge, type TBadgeTone } from '@/Core/Ui/Badge';
import { Button } from '@/Core/Ui/Button';
import { Card } from '@/Core/Ui/Card';
import { ConfirmPanel } from '@/Core/Ui/ConfirmPanel';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { Row, Rows } from '@/Core/Ui/Row';
import { Skeleton } from '@/Core/Ui/Skeleton';
import { useT } from '@/I18n/useT';
import { UpdateCommand } from '@/Modules/System/Components/UpdateCommand';
import { useApplyUpdate } from '@/Modules/System/Hooks/useUpdates';
import type { TApplyState, TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

const STATE_TONES: Record<TApplyState, TBadgeTone> = {
  idle: 'mute',
  pending: 'queue',
  running: 'info',
  succeeded: 'ok',
  failed: 'bad',
  rolled_back: 'warn',
  needs_attention: 'bad',
};

const BUSY_STATES: readonly TApplyState[] = ['pending', 'running'];

const Ltr = ({ children }: { children: string }) => (
  <bdi dir="ltr" className="font-mono">
    {children}
  </bdi>
);

const Progress = ({ status }: { status: TUpdateStatus }) => {
  const t = useT();
  const { Apply } = status;
  if (Apply.State === 'idle') return null;

  return (
    <Rows label={t('updates.apply.progress')}>
      <Row title={t('updates.apply.state')} sub={t(`updates.apply.state.${Apply.State}.body`)} end={<Badge tone={STATE_TONES[Apply.State]}>{t(`updates.apply.state.${Apply.State}`)}</Badge>} />
      {Apply.From === undefined || Apply.To === undefined ? null : (
        <Row
          title={t('updates.apply.versions')}
          end={
            <>
              <Ltr>{Apply.From}</Ltr>
              <span aria-hidden="true">{'→'}</span>
              <Ltr>{Apply.To}</Ltr>
            </>
          }
        />
      )}
      {Apply.Step === '' ? null : <Row title={t('updates.apply.step')} end={<Ltr>{Apply.Step}</Ltr>} />}
      {Apply.Code === '' ? null : <Row title={t('updates.apply.code')} end={<Ltr>{Apply.Code}</Ltr>} />}
      {Apply.DatabaseRestored ? <Row title={t('updates.apply.restored')} sub={t('updates.apply.restored.body')} /> : null}
    </Rows>
  );
};

const Attention = ({ status }: { status: TUpdateStatus }) => {
  const t = useT();
  const { Apply } = status;
  if (Apply.State !== 'needs_attention') return null;

  return (
    <div className="grid gap-3 px-card pb-card">
      <InlineAlert accent="failed" title={t('updates.apply.attention')}>
        {t('updates.apply.attention.body')}
      </InlineAlert>
      {Apply.Commands.map((command) => (
        <UpdateCommand key={command} command={command} />
      ))}
    </div>
  );
};

export const UpdateApplyCard = ({ status }: { status: TUpdateStatus }) => {
  const t = useT();
  const mfa = useMfaStatus();
  const methods = useFactorMethods();
  const apply = useApplyUpdate();
  const [Confirming, setConfirming] = useState(false);
  const version = status.Latest?.Version;
  const action = useFactorAction(methods ?? ['password'], async (proof: () => Promise<TCurrentFactor>) =>
    apply(version ?? '', await proof()),
  );
  const busy = BUSY_STATES.includes(status.Apply.State);
  const ready = status.Enabled && status.Available && version !== undefined && !busy && !status.Expired;

  if (mfa.data === undefined || methods === undefined) {
    return (
      <Card title={t('updates.apply.title')} icon="download">
        <div className="px-card py-3">
          <Skeleton label={t('ui.loading')} lines={2} />
        </div>
      </Card>
    );
  }

  const HandleConfirm = () => {
    void action.Run().then((saved) => {
      if (saved === null) return;
      setConfirming(false);
      action.Reset();
    });
  };

  return (
    <Card title={t('updates.apply.title')} icon="download">
      <div className="grid gap-3 px-card py-3">
        <p className="m-0 text-body-sm text-secondary">{t('updates.apply.about')}</p>
        {mfa.data.Enabled ? null : <InlineAlert accent="awaiting" title={t('updates.apply.secondFactor')} />}
        {Confirming || version === undefined ? null : (
          <Button
            variant="primary"
            iconStart="download"
            className="justify-self-start"
            disabled={!ready || !mfa.data.Enabled}
            onClick={() => {
              setConfirming(true);
            }}
          >
            {t('updates.apply.now')}
          </Button>
        )}
      </div>
      {Confirming && version !== undefined ? (
        <ConfirmPanel
          question={t('updates.apply.question', { version })}
          confirm={t('updates.apply.confirm')}
          icon="download"
          methods={methods}
          action={action}
          onConfirm={HandleConfirm}
          onCancel={() => {
            setConfirming(false);
            action.Reset();
          }}
        />
      ) : null}
      <Progress status={status} />
      <Attention status={status} />
    </Card>
  );
};
