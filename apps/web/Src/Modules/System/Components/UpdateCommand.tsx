import { useState } from 'react';

import { Button } from '@/Core/Ui/Button';
import { copyText } from '@/Core/Ui/Clipboard';
import { useT } from '@/I18n/useT';

export const UpdateCommand = ({ command }: { command: string }) => {
  const t = useT();
  const [Copied, setCopied] = useState(false);

  const HandleCopy = () => {
    void copyText(command).then((done) => {
      setCopied(done);
    });
  };

  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      <code dir="ltr" className="min-w-0 flex-1 basis-64 overflow-x-auto rounded-md border border-line bg-wash px-3 py-2 font-mono text-body-sm text-primary">
        {command}
      </code>
      <Button size="sm" variant="secondary" iconStart={Copied ? 'check' : 'copy'} onClick={HandleCopy}>
        {t(Copied ? 'updates.command.copied' : 'updates.command.copy')}
      </Button>
    </div>
  );
};
