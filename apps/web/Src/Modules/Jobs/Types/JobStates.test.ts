import { describe, expect, it } from 'vitest';

import { JOBS_GUIDE_URL } from '@/Modules/Jobs/Types/JobStates';

describe('the jobs guide link', () => {
  it('opens the Arabic guide in Arabic and the English mirror in English, each at its own heading', () => {
    expect(JOBS_GUIDE_URL.ar).toBe('https://khaymah.github.io/dhow/ar/guides/jobs.html#إنشاء-تشغيل-عبر-api');
    expect(JOBS_GUIDE_URL.en).toBe('https://khaymah.github.io/dhow/en/guides/jobs.html#create-a-job-through-the-api');
  });
});
