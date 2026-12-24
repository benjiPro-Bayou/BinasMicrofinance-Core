import { ButtonLink, Note, PageHead } from '@binas/ui-web';

export default function NotFound() {
  return (
    <>
      <PageHead title="Page not found" />
      <Note tone="wait">This address does not exist, or the page was moved.</Note>
      <div className="row"><ButtonLink href="/">Go to the start</ButtonLink></div>
    </>
  );
}
