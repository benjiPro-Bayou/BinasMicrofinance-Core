import { Note } from '@binas/ui-web';
import type { Schemas } from '@binas/api-client';
import { TestCode } from '@binas/staff-web/codes';

/** After a first password or a reset. An administrator never sees the code, only in a test copy. */
export function CodeWent({ sent }: { sent: Schemas['CodeSent'] }) {
  return (
    <>
      {sent.sent
        ? <Note tone="good">A code with 8 digits is on the way to the registered phone. With &quot;Forgot password or first sign in?&quot; the user chooses a password.</Note>
        : <Note tone="wait">It is saved, but no SMS company took the code. Open the user and send it again later.</Note>}
      <TestCode code={sent.test_code} />
    </>
  );
}
