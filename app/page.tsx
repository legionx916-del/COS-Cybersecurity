import { redirect } from 'next/navigation';

// The assistant is the front door of Omnibot Buddy. The command center and the
// lower-level execution console remain one click away and keep working.
export default function Home() {
  redirect('/assistant');
}
