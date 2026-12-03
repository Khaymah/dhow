import type { TLocale } from '@/I18n/Locale';

export const DOCS_BASE_URL = 'https://khaymah.github.io/dhow/';
export const REPO_FILE_URL = 'https://github.com/Khaymah/dhow/blob/main/';

const DOCS_PATH = /^[a-z0-9][a-z0-9/_-]*\.md(?:#[^\s#]+)?$/;

export const docsUrl = (path: string, locale: TLocale): string | null => {
  if (!DOCS_PATH.test(path) || path.includes('..') || path.includes('//')) return null;
  return encodeURI(`${DOCS_BASE_URL}${locale}/${path.replace(/\.md(?=#|$)/, '.html')}`);
};
