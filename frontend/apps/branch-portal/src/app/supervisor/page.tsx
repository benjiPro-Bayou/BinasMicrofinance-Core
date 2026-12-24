import { redirect } from 'next/navigation';

/** The approved menu of a supervisor begins with what waits. */
export default function Start() {
  redirect('/supervisor/to-check');
}
