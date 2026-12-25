import { RotateCcw } from 'lucide-react';
import { undoRevert } from '../state/actions';
import { useStore } from '../state/store';
import { useT } from '../lib/i18n';

export function RevertPanel() {
  const revert = useStore((s) => s.chat.revert);
  const running = useStore((s) => s.chat.running);
  const t = useT();
  if (!revert?.files?.length) return null;
  const files = revert.files.filter(
    (file) => !file.status || file.status === 'restored' || file.status === 'deleted',
  );
  if (!files.length) return null;
  const totalAdd = files.reduce((sum, file) => sum + (file.additions ?? 0), 0);
  const totalDel = files.reduce((sum, file) => sum + (file.deletions ?? 0), 0);
  return (
    <section className="revert-panel" aria-label={t('revert.changes')}>
      <div className="revert-head">
        <span className="revert-title">{t('revert.changes')}</span>
        <span className="revert-total">
          {totalAdd > 0 ? <span className="diff-add">+{totalAdd}</span> : null}
          {totalDel > 0 ? <span className="diff-del">-{totalDel}</span> : null}
        </span>
        <button
          type="button"
          className="revert-undo"
          disabled={running || !revert.revertId}
          title={t('revert.undoTitle')}
          onClick={() => void undoRevert(revert.revertId)}
        >
          <RotateCcw size={12} />
          <span>{t('revert.undo')}</span>
        </button>
      </div>
      <div className="revert-files">
        {files.map((file, index) => {
          const additions = file.additions ?? 0;
          const deletions = file.deletions ?? 0;
          return (
            <div className="revert-file" key={`${file.path}-${index}`} title={file.path}>
              <span className="revert-path">{file.path}</span>
              <span className="revert-file-stats">
                {additions > 0 ? <span className="diff-add">+{additions}</span> : null}
                {deletions > 0 ? <span className="diff-del">-{deletions}</span> : null}
              </span>
            </div>
          );
        })}
      </div>
    </section>
  );
}
