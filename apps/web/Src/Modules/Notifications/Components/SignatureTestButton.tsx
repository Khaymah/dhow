import { useState } from 'react';

import { isApiError } from '@/Core/Api/ApiError';
import { formatClock } from '@/Core/Format/TimeFormat';
import { useApiErrorText } from '@/Core/Hooks/useApiErrorText';
import { useCountdown } from '@/Core/Hooks/useCountdown';
import type { TAccent } from '@/Core/Ui/Accent';
import { Button } from '@/Core/Ui/Button';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { useT } from '@/I18n/useT';
import { testSignature, type TNotificationChannel, type TSignatureTest } from '@/Modules/Notifications/Api/NotificationsApi';

export interface ISignatureTestButtonProps {
  organizationId: string;
  projectId: string;
  channel: TNotificationChannel;
}

const OUTCOME_ACCENT: Record<TSignatureTest['Outcome'], TAccent> = {
  accepted: 'awaiting',
  rejected: 'live',
  unreachable: 'queued',
};

export const SignatureTestButton = ({ organizationId, projectId, channel }: ISignatureTestButtonProps) => {
  const t = useT();
  const errorText = useApiErrorText();
  const Countdown = useCountdown();
  const [Busy, setBusy] = useState(false);
  const [Outcome, setOutcome] = useState<TSignatureTest['Outcome'] | null>(null);
  const [Notice, setNotice] = useState<string | null>(null);
  const locked = Countdown.Remaining > 0;

  const HandleTest = () => {
    setBusy(true);
    setOutcome(null);
    setNotice(null);
    testSignature(organizationId, projectId, channel.Id)
      .then((result) => {
        setOutcome(result.Outcome);
      })
      .catch((error: unknown) => {
        if (isApiError(error) && error.RetryAfterSeconds !== null) Countdown.Start(error.RetryAfterSeconds);
        setNotice(errorText(error));
      })
      .finally(() => {
        setBusy(false);
      });
  };

  return (
    <>
      <Button
        size="sm"
        variant="ghost"
        iconStart="shield"
        disabled={Busy || locked || !channel.Enabled}
        aria-label={t('notifications.signature.aria', { name: channel.Name })}
        onClick={HandleTest}
      >
        {locked ? t('throttle.retryIn', { time: formatClock(Countdown.Remaining) }) : t('notifications.signature.button')}
      </Button>
      {Outcome !== null ? (
        <div className="basis-full">
          <InlineAlert focus accent={OUTCOME_ACCENT[Outcome]} title={t(`notifications.signature.${Outcome}.title`, { name: channel.Name })}>
            {t(`notifications.signature.${Outcome}.body`)}
          </InlineAlert>
        </div>
      ) : null}
      {Notice ? (
        <div className="basis-full">
          <InlineAlert focus accent="failed" title={t('notifications.signature.failed', { name: channel.Name })}>
            {Notice}
          </InlineAlert>
        </div>
      ) : null}
    </>
  );
};
