import { zodResolver } from '@hookform/resolvers/zod';
import { useQueryClient } from '@tanstack/react-query';
import { useRef, useState } from 'react';
import { useForm } from 'react-hook-form';

import { isApiError } from '@/Core/Api/ApiError';
import { grantsAdmin } from '@/Core/Auth/AuthTypes';
import { useCurrentMembership } from '@/Core/Auth/useMe';
import { useFactorMethods } from '@/Core/Auth/useMfaStatus';
import { NAME_MAX } from '@/Core/Forms/Fields';
import { applyFieldErrors } from '@/Core/Hooks/FormErrors';
import { useApiErrorText } from '@/Core/Hooks/useApiErrorText';
import { useFactorAction } from '@/Core/Hooks/useFactorAction';
import { useFormMessage } from '@/Core/Hooks/useFormMessage';
import { useToastStore } from '@/Core/Store/useToastStore';
import { Button } from '@/Core/Ui/Button';
import { FactorFields } from '@/Core/Ui/FactorFields';
import { Field } from '@/Core/Ui/Field';
import { InlineAlert } from '@/Core/Ui/InlineAlert';
import { Input } from '@/Core/Ui/Input';
import { Skeleton } from '@/Core/Ui/Skeleton';
import { useT } from '@/I18n/useT';
import { createTeam, type TTeamDetail } from '@/Modules/Organization/Api/OrganizationApi';
import { NO_ROLE, TeamRolePicker, type TTeamRoleChoice } from '@/Modules/Organization/Components/TeamRolePicker';
import { teamsKey } from '@/Modules/Organization/Hooks/useOrganization';
import { TEAM_DESCRIPTION_MAX, TEAM_FIELDS, teamFormSchema, type TTeamForm } from '@/Modules/Organization/Types/Forms';

export interface ITeamNewBodyProps {
  onCreated: (teamId: string) => void;
}

export const TeamNewBody = ({ onCreated }: ITeamNewBodyProps) => {
  const t = useT();
  const message = useFormMessage();
  const errorText = useApiErrorText();
  const client = useQueryClient();
  const membership = useCurrentMembership();
  const Push = useToastStore((state) => state.Push);
  const [Role, setRole] = useState<TTeamRoleChoice>(NO_ROLE);
  const [Busy, setBusy] = useState(false);
  const [Notice, setNotice] = useState<string | null>(null);
  const methods = useFactorMethods();
  const Pending = useRef<TTeamForm>({ Name: '', Description: '' });
  const organizationId = membership?.OrganizationId ?? '';
  const action = useFactorAction<TTeamDetail>(methods ?? ['password'], async (proof) =>
    createTeam(organizationId, Pending.current.Name, Pending.current.Description, Role === NO_ROLE ? undefined : Role, await proof()),
  );
  const form = useForm<TTeamForm>({ resolver: zodResolver(teamFormSchema), defaultValues: { Name: '', Description: '' } });
  const { errors } = form.formState;
  const needsFactor = Role !== NO_ROLE && grantsAdmin(Role);

  if (membership === undefined) return <Skeleton label={t('ui.loading')} lines={4} />;

  const Created = (team: TTeamDetail) => {
    void client.invalidateQueries({ queryKey: teamsKey(organizationId) });
    Push({ Id: `team-created-${team.Id}`, Accent: 'live', Title: t('team.created', { name: team.Name }) });
    onCreated(team.Id);
  };

  const HandleAdmin = async (values: TTeamForm) => {
    Pending.current = values;
    setNotice(null);
    const team = await action.Run();
    if (team !== null) Created(team);
  };

  const HandleValid = async (values: TTeamForm) => {
    if (needsFactor) {
      await HandleAdmin(values);
      return;
    }
    setBusy(true);
    setNotice(null);
    try {
      const team = await createTeam(organizationId, values.Name, values.Description, Role === NO_ROLE ? undefined : Role);
      Created(team);
    } catch (error) {
      if (!(isApiError(error) && applyFieldErrors(form, error, TEAM_FIELDS))) {
        setNotice(isApiError(error) ? errorText(error) : t('api.error.unknown'));
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <form noValidate onSubmit={(event) => void form.handleSubmit(HandleValid)(event)} className="grid gap-4">
      {Notice ? <InlineAlert accent="failed" title={Notice} /> : null}
      <Field label={t('team.name')} error={message(errors.Name?.message)}>
        <Input maxLength={NAME_MAX} autoComplete="off" {...form.register('Name')} />
      </Field>
      <Field label={t('team.description')} error={message(errors.Description?.message)}>
        <Input maxLength={TEAM_DESCRIPTION_MAX} autoComplete="off" {...form.register('Description')} />
      </Field>
      <div className="grid gap-1.5">
        <span className="text-body-sm text-secondary">{t('team.role')}</span>
        <TeamRolePicker actor={membership.Role} value={Role} onChange={setRole} disabled={Busy || action.Busy} />
      </div>
      {needsFactor ? (
        <div className="grid gap-3 border-t border-line pt-4">
          <p className="m-0 text-body-sm text-secondary">{t('team.factor.about')}</p>
          {action.Notice ? <InlineAlert accent="failed" title={action.Notice} /> : null}
          <FactorFields methods={methods ?? ['password']} draft={action.Draft} onChange={action.SetDraft} disabled={action.Busy} />
        </div>
      ) : null}
      <Button type="submit" variant="primary" className="justify-self-start" disabled={Busy || action.Busy}>
        {Busy || action.Busy ? t('team.creating') : t('team.create')}
      </Button>
    </form>
  );
};
