import { redirect } from 'next/navigation';

// The command center is the front door of the application. The lower-level
// execution console moved to /console and keeps working for operators.
export default function Home() {
  redirect('/command-center');
}
