import { useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';

import type { TFactorMethod } from '@/Core/Auth/Factor';
import { formatClock } from '@/Core/Format/TimeFormat';
import { useFactorAction } from '@/Core/Hooks/useFactorAction';
import { Button } from '@/Core/Ui/Button';
import { Card } from '@/Core/Ui/Card';
import { ChoiceList } from '@/Core/Ui/ChoiceList';
import { EmptyState } from '@/Core/Ui/EmptyState';
import { FactorFields } from '@/Core/Ui/FactorFields';
import { FactorGate } from '@/Core/Ui/FactorGate';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { Input } from '@/Core/Ui/Input';
import { Skeleton } from '@/Core/Ui/Skeleton';
import { useT } from '@/I18n/useT';
import {
  createRegistrationToken,
  registrationTokensKey,
  type TCreatedRegistrationToken,
  type TCreateRegistrationToken,
} from '@/Modules/Runners/Api/RunnersApi';
import { HintedField } from '@/Modules/Runners/Components/HintedField';
import { useRunnerAccess } from '@/Modules/Runners/Hooks/useRunnerAccess';
import { RunnerTokenCreated } from '@/Modules/Runners/Components/RunnerTokenCreated';
import {
  DEFAULT_EXPIRY,
  EXPIRY_HOURS,
  expirySeconds,
  LABEL_EXAMPLE,
  labelsValid,
  MAX_USES_LIMIT,
  RESERVED_PREFIX,
  splitLabels,
  TOKEN_DESCRIPTION_MAX,
  type TExpiryHours,
} from '@/Modules/Runners/Types/RunnerView';

export interface IRunnerNewBodyProps {
  onDone: () => void;
}

interface IFormProps {
  organizationId: string;
  methods: readonly TFactorMethod[];
  onCreated: (created: TCreatedRegistrationToken) => void;
}

const usesValid = (raw: string): boolean => /^\d+$/.test(raw) && Number(raw) >= 1 && Number(raw) <= MAX_USES_LIMIT;

const TokenForm = ({ organizationId, methods, onCreated }: IFormProps) => {
  const t = useT();
  const client = useQueryClient();
  const [Description, setDescription] = useState('');
  const [Labels, setLabels] = useState('');
  const [Uses, setUses] = useState('1');
  const [Expiry, setExpiry] = useState<TExpiryHours>(DEFAULT_EXPIRY);
  const [Problem, setProblem] = useState<{ Labels?: string; Uses?: string }>({});
  const Pending = useRef<TCreateRegistrationToken>({ MaxUses: 1, ExpiresInSeconds: expirySeconds(DEFAULT_EXPIRY) });
  const action = useFactorAction<TCreatedRegistrationToken>(methods, async (proof) =>
    createRegistrationToken(organizationId, Pending.current, await proof()),
  );
  const Busy = action.Busy;
  const Locked = action.Countdown.Remaining > 0;
  const submitText = Locked ? t('throttle.retryIn', { time: formatClock(action.Countdown.Remaining) }) : Busy ? t('runners.new.submitting') : t('runners.new.submit');

  const HandleSubmit = () => {
    const labels = splitLabels(Labels);
    const next = {
      Labels: labelsValid(labels) ? undefined : t('runners.new.error.labels', { prefix: RESERVED_PREFIX }),
      Uses: usesValid(Uses.trim()) ? undefined : t('runners.new.error.uses', { max: MAX_USES_LIMIT }),
    };
    setProblem(next);
    if (next.Labels !== undefined || next.Uses !== undefined) return;
    Pending.current = { Description: Description.trim(), Labels: labels, MaxUses: Number(Uses.trim()), ExpiresInSeconds: expirySeconds(Expiry) };
    void action.Run().then((created) => {
      if (created === null) return;
      void client.invalidateQueries({ queryKey: registrationTokensKey(organizationId) });
      onCreated(created);
    });
  };

  return (
    <form
      noValidate
      className="grid gap-5"
      onSubmit={(event) => {
        event.preventDefault();
        HandleSubmit();
      }}
    >
      <p className="m-0 text-body-sm text-secondary">{t('runners.new.lead')}</p>
      {action.Notice ? <InlineAlert accent="failed" title={action.Notice} /> : null}
      <HintedField label={t('runners.new.description')} hint={t('runners.new.description.hint')}>
          <Input
            maxLength={TOKEN_DESCRIPTION_MAX}
            autoComplete="off"
            value={Description}
            disabled={Busy}
            onChange={(event) => {
              setDescription(event.target.value);
            }}
          />
      </HintedField>
      <HintedField label={t('runners.new.labels')} hint={t('runners.new.labels.hint', { example: LABEL_EXAMPLE, prefix: RESERVED_PREFIX })} error={Problem.Labels}>
          <Input
            dir="ltr"
            autoComplete="off"
            spellCheck={false}
            value={Labels}
            disabled={Busy}
            onChange={(event) => {
              setLabels(event.target.value);
            }}
          />
      </HintedField>
      <HintedField label={t('runners.new.uses')} hint={t('runners.new.uses.hint', { max: MAX_USES_LIMIT })} error={Problem.Uses}>
          <Input
            type="number"
            inputMode="numeric"
            min={1}
            max={MAX_USES_LIMIT}
            value={Uses}
            disabled={Busy}
            className="max-w-32"
            onChange={(event) => {
              setUses(event.target.value);
            }}
          />
      </HintedField>
      <div className="grid gap-1.5">
        <span className="text-body-sm text-secondary">{t('runners.new.expiry')}</span>
        <ChoiceList
          label={t('runners.new.expiry')}
          choices={EXPIRY_HOURS.map((hours) => ({ value: hours, title: t(`runners.new.expiry.${hours}`) }))}
          value={Expiry}
          onChange={setExpiry}
          disabled={Busy}
        />
      </div>
      <div className="grid gap-3 border-t border-line pt-4">
        <p className="m-0 text-body-sm text-secondary">{t('runners.new.factor.about')}</p>
        <FactorFields methods={methods} draft={action.Draft} onChange={action.SetDraft} disabled={Busy} />
        <Button type="submit" variant="primary" iconStart="key" className="justify-self-start" disabled={Busy || Locked}>
          {submitText}
        </Button>
      </div>
    </form>
  );
};

export const RunnerNewBody = ({ onDone }: IRunnerNewBodyProps) => {
  const t = useT();
  const access = useRunnerAccess();
  const [Created, setCreated] = useState<TCreatedRegistrationToken | null>(null);

  if (access.Kind === 'loading') return <Skeleton label={t('ui.loading')} lines={5} />;
  if (access.Kind === 'denied' || !access.Manager) {
    return (
      <Card>
        <EmptyState icon="shield" text={t('runners.new.forbidden')} />
      </Card>
    );
  }
  if (Created !== null) return <RunnerTokenCreated created={Created} onDone={onDone} />;
  return <FactorGate>{(methods) => <TokenForm organizationId={access.OrganizationId} methods={methods} onCreated={setCreated} />}</FactorGate>;
};
