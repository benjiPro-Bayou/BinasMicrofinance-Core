'use client';

import { useState } from 'react';
import { Gauge, UserPlus, Upload } from 'lucide-react';
import {
  Button, Card, CheckField, Chip, Confirm, Details, Fields, Figures, FindField, Note, PageHead, Pager, Pills, SearchBox, SelectField, Table, Tabs, TextArea, TextField, Tiles, Tools,
  type Choice, type Tone,
} from '@binas/ui-web';

type Client = { id: string; name: string; office: string; phone: string; loan: string; savings: string; status: string; tone: Tone };
const clients: Client[] = [
  ['Almaz Tesfaye', 'Bole', '+251 9•• ••• 247', '36,295.45', '28,845.00', 'Active', 'good'],
  ['Bekele Worku', 'Bole', '+251 9•• ••• 310', '0.00', '6,200.00', 'Active', 'good'],
  ['Chaltu Dinsa', 'Bole', '+251 9•• ••• 552', '21,300.40', '940.00', 'Late', 'bad'],
  ['Hana Mulugeta', 'Adama', '+251 9•• ••• 664', '0.00', '1,500.00', 'Active', 'good'],
  ['Ibsa Tolera', 'Bole', '+251 9•• ••• 871', '0.00', '0.00', 'Pending', 'wait'],
  ['Fikru Lemma', 'Hawassa', '+251 9•• ••• 129', '0.00', '0.00', 'Closed', 'off'],
].map(([name, office, phone, loan, savings, status, tone], i) => ({ id: String(i), name, office, phone, loan, savings, status, tone }) as Client);

const districts = ['Addis Ababa district', 'East district', 'South district', 'North district'];
// As many as the institution will have, so the search field is tried at its real size.
const offices: Choice[] = Array.from({ length: 800 }, (_, i) => ({ id: String(i), name: `Branch ${String(i + 1).padStart(3, '0')}`, note: districts[i % 4] }));
const findOffice = async (text: string) => {
  const words = text.toLowerCase().split(/\s+/);
  return offices.filter((o) => words.every((w) => `${o.name} ${o.note}`.toLowerCase().includes(w))).slice(0, 8);
};

export function Parts() {
  const [office, setOffice] = useState<Choice>();
  const [status, setStatus] = useState('All');
  const [text, setText] = useState('');
  const [asking, setAsking] = useState(false);
  const shown = clients.filter((c) => (status === 'All' || c.status === status) && c.name.toLowerCase().includes(text.toLowerCase()));
  return (
    <>
      <PageHead title="Shared parts" crumb="For building. All people and figures are samples.">
        <Button look="main" icon={UserPlus}>New client</Button>
        <Button icon={Upload}>Import</Button>
      </PageHead>
      <Tabs label="Parts" items={[
        { name: 'List', content: (
          <>
            <Pills label="Status" value={status} onChange={setStatus} options={['All', 'Active', 'Pending', 'Late', 'Closed'].map((value) => ({ value, name: value }))} />
            <Tools>
              <SearchBox label="Name, account or phone" value={text} onChange={setText} />
              <FindField hideLabel label="Office" placeholder="All offices" value={office} onChange={setOffice} find={findOffice} />
            </Tools>
            <Table label="Clients" rows={shown} rowKey={(c) => c.id} empty="No client fits this search." columns={[
              { name: 'Client', cell: (c) => <a href="#content">{c.name}</a> },
              { name: 'Office', cell: (c) => c.office },
              { name: 'Mobile', cell: (c) => <span className="num">{c.phone}</span> },
              { name: 'Loan balance', right: true, cell: (c) => c.loan },
              { name: 'Savings', right: true, cell: (c) => c.savings },
              { name: 'Status', cell: (c) => <Chip tone={c.tone}>{c.status}</Chip> },
            ]} />
            <Pager from={1} shown={shown.length} thing="clients" onNext={() => undefined} />
          </>
        ) },
        { name: 'Form', content: (
          <Card title="New user">
            <Fields>
              <TextField label="Full name" required />
              <TextField label="Mobile" hint="The code at sign in goes here" problem="This number is too short." defaultValue="+251 911" />
              <FindField label="Office" required value={office} onChange={setOffice} find={findOffice} hint="Try: 12 east" />
              <SelectField label="Role" options={[{ value: 'teller', name: 'Teller' }, { value: 'manager', name: 'Branch manager' }]} />
              <CheckField label="Must change the password" defaultChecked />
              <TextArea label="Note" />
            </Fields>
            <div className="row">
              <Button look="main">Send for approval</Button>
              <Button look="danger" onClick={() => setAsking(true)}>Ask to block</Button>
            </div>
          </Card>
        ) },
        { name: 'Other', content: (
          <>
            <Figures items={[{ name: 'Users', value: '86', note: '3 locked' }, { name: 'Offices', value: '804', note: '1 opened this year' }, { name: 'Failed jobs', value: '1', note: 'Last night' }]} />
            <Tiles items={[{ icon: UserPlus, name: 'New user', note: 'Give access to a person', href: '/administration/users' }, { icon: Gauge, name: 'Office limits', note: 'For a district or a branch', href: '/administration/office-limits' }]} />
            <Card title="Office"><Details items={[['Name', 'Bole'], ['District', 'Addis Ababa district'], ['Code', '0001']]} /></Card>
            <Note>Nothing changes until a second person approves.</Note>
            <Note tone="wait">Two drawers are still open.</Note>
            <Note tone="good">Saved.</Note>
            <Table label="Loading sample" columns={[{ name: 'Office', cell: () => '' }, { name: 'Staff', cell: () => '' }]} rowKey={() => ''} />
          </>
        ) },
      ]} />
      <Confirm open={asking} title="Block this user?" action="Ask to block" danger onConfirm={() => setAsking(false)} onClose={() => setAsking(false)}>
        The user cannot sign in once a second person has approved it.
      </Confirm>
    </>
  );
}
