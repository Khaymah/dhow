import { Banner } from '@/Core/Ui/Banner';
import { useT } from '@/I18n/useT';
import { useKeyRotationNotice } from '@/Modules/System/Hooks/useKeyRotationNotice';

export const KeyRotationNotice = () => {
  const t = useT();
  const notice = useKeyRotationNotice();

  if (!notice.visible) return null;

  return (
    <Banner
      accent="awaiting"
      title={t('keys.rotated.title')}
      body={t('keys.rotated.body')}
      className="mb-4"
      dismissLabel={t('keys.rotated.dismiss')}
      onDismiss={notice.Dismiss}
    />
  );
};
