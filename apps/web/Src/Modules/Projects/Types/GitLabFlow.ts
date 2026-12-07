export const GITLAB_CALLBACK_PATH = '/connect/gitlab/callback';

const FLOW_KEY = 'dhow.gitlab.flow';
const MAX_PARAM = 4096;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

export interface IGitLabFlowTarget {
  OrganizationId: string;
  ProjectId: string;
}

export interface IGitLabCallback {
  State: string;
  Code: string;
  Error: string;
}

export const rememberGitLabFlow = (target: IGitLabFlowTarget): void => {
  window.sessionStorage.setItem(FLOW_KEY, JSON.stringify(target));
};

export const takeGitLabFlow = (): IGitLabFlowTarget | null => {
  const raw = window.sessionStorage.getItem(FLOW_KEY);
  window.sessionStorage.removeItem(FLOW_KEY);
  if (raw === null) return null;
  try {
    const value: unknown = JSON.parse(raw);
    if (typeof value !== 'object' || value === null) return null;
    const { OrganizationId, ProjectId } = value as Partial<IGitLabFlowTarget>;
    return typeof OrganizationId === 'string' && typeof ProjectId === 'string' && UUID.test(OrganizationId) && UUID.test(ProjectId)
      ? { OrganizationId, ProjectId }
      : null;
  } catch {
    return null;
  }
};

const param = (params: URLSearchParams, name: string): string => {
  const value = params.get(name) ?? '';
  return value.length > MAX_PARAM ? '' : value;
};

export const gitLabCallbackOf = (search: string): IGitLabCallback => {
  const params = new URLSearchParams(search);
  return { State: param(params, 'state'), Code: param(params, 'code'), Error: param(params, 'error') };
};
