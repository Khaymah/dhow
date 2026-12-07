import { Card } from '@/Core/Ui/Card';
import { useT } from '@/I18n/useT';
import { UpdateCommand } from '@/Modules/System/Components/UpdateCommand';
import type { TUpdateImage, TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

const composeCommands = (image: TUpdateImage): string[] => [
  `DHOW_IMAGE=${image.Repository}@${image.IndexDigest}`,
  'docker compose pull',
  'docker compose up -d',
];

export const UpdateManualCard = ({ status }: { status: TUpdateStatus }) => {
  const t = useT();
  const image = status.Latest?.Image;

  return (
    <Card title={t('updates.manual.title')} icon="terminal">
      <div className="grid gap-3 px-card py-3">
        <p className="m-0 text-body-sm text-secondary">{t('updates.manual.body')}</p>
        {status.Available && image !== undefined ? (
          <>
            <p className="m-0 text-body-sm text-secondary">{t('updates.manual.env')}</p>
            {composeCommands(image).map((command) => (
              <UpdateCommand key={command} command={command} />
            ))}
          </>
        ) : (
          <p className="m-0 text-body-sm text-tertiary">{t('updates.manual.none')}</p>
        )}
      </div>
    </Card>
  );
};
