import React, { useState } from 'react';
import { ScrollView, View, useWindowDimensions } from 'react-native';
import Animated, { ZoomIn } from 'react-native-reanimated';
import { fullDay, money } from '@binas/format';
import { AppLogo, Bead, Button, Buttons, Card, Chip, Facts, Group, H, Icon, NightSky, P, Panel, Product, Row, Screen, Search, Steps, Tabs, Tap, Txt, Waves, color, shadow, tick, type IconName } from '@binas/ui-mobile';
import { DELIVERY, MINI_APPS, NEW_APPS, PRODUCTS, SHOPS, TODAY, product, type MiniApp as Mini, type MiniCategory, type ShopGroup } from '../../data/sample';
import { cartAdd, cartSum, set, showBanner, useStore, type Intent } from '../../data/store';
import { useGo, useParams, type Go } from '../../navigation/go';

const items = (n: number) => `${n} ${n === 1 ? 'item' : 'items'}`;
export const openMini = (go: Go, name: string) => (name === 'Shop' ? go.to('Shop') : go.to('MiniApp', { name }));
const CATS: ['All' | MiniCategory, IconName][] = [['All', 'layout-grid'], ['Travel', 'car'], ['Shops', 'shopping-bag'], ['Equb', 'coins'], ['Donate', 'hand-heart'], ['Other', 'newspaper']];

const MiniRow = ({ m }: { m: Mini }) => {
  const go = useGo();
  return <Row lead={<AppLogo icon={m.icon} tint={m.tint} size={50} off={m.closed} />} title={m.name} sub={m.company} right={m.closed ? <Chip>Closed now</Chip> : <View style={{ borderRadius: 99, backgroundColor: color.tint, paddingHorizontal: 18, paddingVertical: 9 }}><Txt size={14.5} w="semi" c={color.deep}>Open</Txt></View>} onPress={m.closed ? undefined : () => openMini(go, m.name)} />;
};
export function MiniApps() {
  const go = useGo();
  const { width } = useWindowDimensions();
  const [cat, setCat] = useState<'All' | MiniCategory>('All');
  const [q, setQ] = useState('');
  const word = q.trim().toLowerCase();
  const hits = word ? MINI_APPS.filter((m) => `${m.name} ${m.company} ${m.group}`.toLowerCase().includes(word)) : null;
  const half = (width - 36 - 14) / 2;
  // The line around a box in the Light look takes a little of its room.
  const slot = (half - 18 - 7 - 2 * (shadow.borderWidth ?? 0)) / 2 - 0.5;
  const ride = MINI_APPS[0]!;
  const Tile = ({ m }: { m: Mini }) => <Tap onPress={() => openMini(go, m.name)} label={m.name} to={0.9} style={{ width: slot, height: slot, borderRadius: 19, backgroundColor: color.tile, alignItems: 'center', justifyContent: 'center' }}><AppLogo icon={m.icon} tint={m.tint} size={50} radius={16} /></Tap>;
  return (
    <Screen tabs title="Mini apps">
      <Search value={q} onChange={setQ} placeholder="Search mini apps" />
      {hits ? (hits.length ? <Group>{hits.map((m) => <MiniRow key={m.name} m={m} />)}</Group> : <P center>Nothing found. Try another word.</P>) : (
        <View style={{ gap: 20 }}>
          <View style={{ flexDirection: 'row', flexWrap: 'wrap', gap: 9 }}>
            {CATS.map(([c, icon]) => { const on = c === cat; return <Tap key={c} onPress={() => { tick(); setCat(c); }} role="tab" state={{ selected: on }} label={c} style={{ width: (width - 36 - 19) / 3, minHeight: 54, flexDirection: 'row', alignItems: 'center', gap: 8, paddingHorizontal: 11, borderRadius: 99, borderWidth: 1, borderColor: on ? color.night : color.pill, backgroundColor: on ? color.night : color.white }}><Icon name={icon} size={28} tone={on ? 'gold' : 'blue'} /><Txt size={14} w="semi" c={on ? color.white : color.ink}>{c}</Txt></Tap>; })}
          </View>
          <Panel id={cat}>
            {cat === 'All' ? (
              <>
                <View style={{ flexDirection: 'row', gap: 14 }}>
                  <View style={{ gap: 10 }}><View style={{ width: half, height: half, borderRadius: 26, padding: 9, gap: 7, flexDirection: 'row', flexWrap: 'wrap', backgroundColor: color.white, ...shadow }}>{NEW_APPS.slice(0, 3).map((m) => <Tile key={m.name} m={m} />)}<Tap onPress={() => go.to('MiniNew')} label="All new apps" to={0.9} style={{ width: slot, height: slot, borderRadius: 19, backgroundColor: color.tile, flexDirection: 'row', flexWrap: 'wrap', gap: 5, alignItems: 'center', justifyContent: 'center', alignContent: 'center' }}>{NEW_APPS.slice(3).map((m) => <AppLogo key={m.name} icon={m.icon} tint={m.tint} size={25} />)}</Tap></View><Txt w="semi" size={15} center>New apps</Txt></View>
                  <View style={{ gap: 10 }}><Tap onPress={() => openMini(go, 'Ride')} label="Ride" style={{ width: half, height: half, borderRadius: 26, padding: 9, backgroundColor: color.white, ...shadow }}><View style={{ flex: 1, borderRadius: 19, backgroundColor: color.tile, alignItems: 'center', justifyContent: 'center', gap: 10 }}><AppLogo icon={ride.icon} tint={ride.tint} size={84} radius={26} /><Txt w="semi" size={15}>Ride</Txt></View></Tap><Txt w="semi" size={15} center>Most used</Txt></View>
                </View>
                {(['Shops', 'Travel', 'Equb', 'Donate', 'Other'] as MiniCategory[]).map((g) => (
                  <View key={g} style={{ gap: 12 }}>
                    <H more="See all" onMore={() => setCat(g)}>{g}</H>
                    <ScrollView horizontal showsHorizontalScrollIndicator={false} style={{ marginHorizontal: -18 }} contentContainerStyle={{ paddingHorizontal: 8, gap: 4 }}>
                      {MINI_APPS.filter((m) => m.group === g).map((m) => <Tap key={m.name} onPress={m.closed ? undefined : () => openMini(go, m.name)} label={m.closed ? `${m.name}, closed now` : m.name} to={0.92} style={{ width: 82, alignItems: 'center', gap: 7, paddingVertical: 3 }}><AppLogo icon={m.icon} tint={m.tint} radius={16} off={m.closed} /><Txt size={13} w="medium" center>{m.name}</Txt>{m.closed ? <Txt size={12} c={color.sub} style={{ marginTop: -6 }}>Closed now</Txt> : null}</Tap>)}
                    </ScrollView>
                  </View>
                ))}
              </>
            ) : <Group>{MINI_APPS.filter((m) => m.group === cat).map((m) => <MiniRow key={m.name} m={m} />)}</Group>}
          </Panel>
          <P>Other companies make these apps. You pay them from your account here. They cannot see your balance or PIN.</P>
        </View>
      )}
    </Screen>
  );
}
export function MiniNew() { const go = useGo(); return <Screen title="New apps" onBack={go.back}><P>Added in the last 30 days.</P><Group>{NEW_APPS.map((m) => <MiniRow key={m.name} m={m} />)}</Group></Screen>; }
export function MiniApp() {
  const go = useGo();
  const { name } = useParams('MiniApp');
  const m = MINI_APPS.find((x) => x.name === name) ?? MINI_APPS[0]!;
  const intent: Intent = { kind: 'mini', amount: m.price, fee: 0, category: m.category, title: m.order, icon: m.icon, to: m.company, sub: `ETB to ${m.company}`, rows: [['Order', m.order], ['Fee', '0.00'], ['Date', fullDay(TODAY)]], button: `Pay ${money(m.price)}`, done: 'Paid', doneText: m.company, miniApp: m.name };
  return (
    <Screen title={m.company} onBack={go.back}>
      <View style={{ minHeight: 260, borderRadius: 22, borderWidth: 1.5, borderStyle: 'dashed', borderColor: '#9FB0D3', alignItems: 'center', justifyContent: 'center', gap: 12, padding: 24 }}><Animated.View entering={ZoomIn.delay(120)}><AppLogo icon={m.icon} tint={m.tint} size={84} /></Animated.View><Txt w="semi" center>{`Mini app of the ${m.company.replace(/[[\]]/g, '').toLowerCase()}`}</Txt><P center>Their screens show here. They are not part of Binas Core.</P></View>
      <Facts rows={[[m.order, money(m.price)]]} total={['Total, ETB', money(m.price)]} />
      <Button label="Pay with Binas Core" onPress={() => go.to('Confirm', { intent, choose: true })} />
      <P center size={13}>Sample. Every mini app opens like this.</P>
    </Screen>
  );
}

// ---------- the Shop, the sample mini app of a shop company
const count = (c: Record<string, number>) => Object.values(c).reduce((t, n) => t + n, 0);
const sum = (c: Record<string, number>) => Object.entries(c).reduce((t, [id, n]) => t + product(id).price * n, 0);
function payOrder(go: Go, order: Record<string, number>) {
  const goods = sum(order);
  const total = goods + DELIVERY;
  go.to('Confirm', { choose: true, intent: { kind: 'shop', amount: total, fee: 0, category: 'shop', title: 'Shop order', icon: 'shopping-bag', to: '[Shop company]', sub: 'ETB to [Shop company]', rows: [['Products', money(goods)], ['How many', items(count(order))], ['Delivery', money(DELIVERY)], ['Fee', '0.00'], ['Bring to', 'House 114, Bole'], ['Arrives', 'Tomorrow, 10:00 to 14:00']], button: `Pay ${money(total)}`, done: 'Paid', doneText: 'to [Shop company]', order } });
}
const Tile = ({ id, height = 122, size = 100 }: { id: string; height?: number; size?: number }) => <View style={{ height, borderRadius: 16, backgroundColor: '#EEF2FB', alignItems: 'center', justifyContent: 'center' }}><Product id={id} size={size} /></View>;

export function Shop() {
  const go = useGo();
  const cart = useStore((s) => s.cart);
  const n = useStore(cartSum);
  const [cat, setCat] = useState<'All' | ShopGroup>('All');
  const [q, setQ] = useState('');
  const word = q.trim().toLowerCase();
  const shops = SHOPS.filter((x) => cat === 'All' || x.group === cat);
  const add = (id: string) => { tick(); cartAdd(id, 1); showBanner(`${product(id).name} added`, `${items(n + 1)} in your cart`, 'shopping-cart'); };
  const cats: ['All' | ShopGroup, string][] = [['All', ''], ['Food', 'honey'], ['Phones', 'phone'], ['Home', 'pot'], ['Clothes', 'scarf']];
  return (
    <Screen title="Shop" onBack={go.back} actions={[{ icon: 'clipboard-list', label: 'My orders', onPress: () => go.to('Orders') }, { icon: 'shopping-cart', label: 'Cart', badge: n, onPress: () => go.to('Cart') }]}>
      <Search value={q} onChange={setQ} placeholder="Search products" />
      {word ? (() => { const f = PRODUCTS.filter((p) => `${p.name} ${p.shop}`.toLowerCase().includes(word)); return f.length ? <Group>{f.map((p) => <Row key={p.id} lead={<View style={{ width: 52 }}><Tile id={p.id} height={52} size={44} /></View>} title={p.name} sub={p.unit} value={money(p.price)} onPress={() => go.to('ShopItem', { id: p.id })} />)}</Group> : <P center>Nothing found. Try another word.</P>; })() : (
        <View style={{ gap: 18 }}>
          <View style={{ flexDirection: 'row', justifyContent: 'space-between' }}>
            {cats.map(([c, face]) => { const on = c === cat; return <Tap key={c} onPress={() => { tick(); setCat(c); }} role="tab" state={{ selected: on }} label={c} to={0.92} style={{ alignItems: 'center', gap: 7, width: 62 }}><View style={{ width: 58, height: 58, borderRadius: 29, borderWidth: on ? 2 : 1, borderColor: on ? color.deep : '#DDE3F0', backgroundColor: color.white, alignItems: 'center', justifyContent: 'center' }}>{face ? <Product id={face} size={42} /> : <Icon name="layout-grid" size={34} />}</View><Txt size={13} w={on ? 'bold' : 'medium'} c={on ? color.deep : color.ink}>{c}</Txt></Tap>; })}
          </View>
          <Panel id={cat}>
            {shops.map((x) => (
              <View key={x.name} style={{ borderRadius: 24, overflow: 'hidden', backgroundColor: color.night, borderWidth: 1, borderColor: color.goldLine }}>
                <NightSky /><Waves hero opacity={0.18} />
                <View style={{ flexDirection: 'row', alignItems: 'center', gap: 13, padding: 14 }}><View style={{ width: 56, height: 56, borderRadius: 28, backgroundColor: color.white, alignItems: 'center', justifyContent: 'center' }}><Product id={x.face} size={42} /></View><View><Txt size={16.5} w="medium" c={color.white}>{x.name}</Txt><Txt size={13.5} c={color.onDark}>{x.where}</Txt></View></View>
                <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ paddingHorizontal: 14, paddingBottom: 16, gap: 10 }}>
                  {PRODUCTS.filter((p) => p.shop === x.name).map((p) => (
                    <View key={p.id} style={{ width: 170, borderRadius: 18, backgroundColor: color.white, padding: 10, gap: 10 }}>
                      <Tap onPress={() => go.to('ShopItem', { id: p.id })} label={`${p.name}, ${money(p.price)} ETB`} style={{ gap: 7 }}><Tile id={p.id} /><View style={{ paddingHorizontal: 3 }}><Txt size={15} w="semi">{p.name}</Txt><Txt size={13} c={color.sub}>{p.unit}</Txt><Txt size={15.5} w="bold" nums>{money(p.price)}<Txt size={12.5} c={color.sub}> ETB</Txt></Txt></View></Tap>
                      <View style={{ flexDirection: 'row', gap: 8 }}>
                        <Tap onPress={() => add(p.id)} label={`Add ${p.name} to cart`} to={0.85} style={{ width: 44, height: 44, borderRadius: 22, backgroundColor: cart[p.id] ? color.deep : color.tint, alignItems: 'center', justifyContent: 'center' }}><Icon name="shopping-cart" size={25} tone={cart[p.id] ? 'onDark' : 'blue'} />{cart[p.id] ? <Animated.View key={cart[p.id]} entering={ZoomIn.duration(200)} style={{ position: 'absolute', right: -3, top: -5, minWidth: 20, height: 20, borderRadius: 10, backgroundColor: color.gold, alignItems: 'center', justifyContent: 'center' }}><Txt size={12} w="bold" line={1.3}>{String(cart[p.id])}</Txt></Animated.View> : null}</Tap>
                        <Tap onPress={() => payOrder(go, { [p.id]: 1 })} label={`Buy ${p.name} now`} style={{ flex: 1, height: 44, borderRadius: 22, borderWidth: 1, borderColor: '#CDD6EA', alignItems: 'center', justifyContent: 'center' }}><Txt size={14.5} w="semi" c={color.deep}>Buy now</Txt></Tap>
                      </View>
                    </View>
                  ))}
                </ScrollView>
              </View>
            ))}
          </Panel>
        </View>
      )}
      <P size={13}>Sample. The Shop is the mini app of [Shop company]. Binas Core takes the payment.</P>
    </Screen>
  );
}
function Stepper({ value, less, more }: { value: number; less: () => void; more: () => void }) {
  const b = (icon: 'minus' | 'plus', label: string, press: () => void) => <Tap onPress={() => { tick(); press(); }} label={label} to={0.85} style={{ width: 44, height: 44, alignItems: 'center', justifyContent: 'center' }}><Icon name={icon} size={20} /></Tap>;
  return <View style={{ flexDirection: 'row', alignItems: 'center', borderRadius: 99, borderWidth: 1, borderColor: color.pill, backgroundColor: color.white }}>{b('minus', 'One less', less)}<Txt w="bold" nums center style={{ minWidth: 24 }}>{String(value)}</Txt>{b('plus', 'One more', more)}</View>;
}
export function ShopItem() {
  const go = useGo();
  const p = product(useParams('ShopItem').id);
  const n = useStore(cartSum);
  const [many, setMany] = useState(1);
  return (
    <Screen title="Product" onBack={go.back} actions={[{ icon: 'shopping-cart', label: 'Cart', badge: n, onPress: () => go.to('Cart') }]}>
      <Card pad={10}><Tile id={p.id} height={250} size={210} /></Card>
      <View style={{ flexDirection: 'row', alignItems: 'flex-start', gap: 12 }}><View style={{ flex: 1 }}><Txt w="display" size={25}>{p.name}</Txt><Txt size={14} c={color.sub}>{`${p.unit}, from ${p.shop}`}</Txt></View><Txt size={18} w="bold" nums>{money(p.price)}<Txt size={13} c={color.sub}> ETB</Txt></Txt></View>
      <Group><Row icon="truck" title="To Bole, tomorrow" sub={`Delivery ${money(DELIVERY)}`} /><Row icon="rotate-ccw" title="Send back in 7 days" sub="Money goes to your account" /></Group>
      <Card style={{ flexDirection: 'row', alignItems: 'center' }}><View style={{ flex: 1 }}><Txt size={13.5} c={color.sub}>Total, ETB</Txt><Txt size={19} w="bold" nums>{money(p.price * many)}</Txt></View><Stepper value={many} less={() => setMany(Math.max(1, many - 1))} more={() => setMany(Math.min(99, many + 1))} /></Card>
      <Buttons><Button label="Buy now" onPress={() => payOrder(go, { [p.id]: many })} /><Button kind="plain" icon="shopping-cart" label="Add to cart" onPress={() => { cartAdd(p.id, many); go.to('Cart'); }} /></Buttons>
    </Screen>
  );
}
export function Cart() {
  const go = useGo();
  const cart = useStore((s) => s.cart);
  const ids = Object.keys(cart);
  const goods = sum(cart);
  return (
    <Screen title="Cart" onBack={go.back} actions={[{ icon: 'clipboard-list', label: 'My orders', onPress: () => go.to('Orders') }]}>
      {ids.length ? (
        <>
          <Group>{ids.map((id) => { const p = product(id); return <View key={id} style={{ flexDirection: 'row', alignItems: 'center', gap: 12, paddingVertical: 12 }}><View style={{ width: 66 }}><Tile id={id} height={66} size={54} /></View><View style={{ flex: 1 }}><Txt size={15} w="semi">{p.name}</Txt><Txt size={13} c={color.sub}>{p.unit}</Txt><Txt size={14.5} w="bold" nums>{money(p.price * cart[id]!)}</Txt></View><Stepper value={cart[id]!} less={() => cartAdd(id, -1)} more={() => cartAdd(id, 1)} /></View>; })}</Group>
          <Group><Row icon="map-pin" title="Bring to" sub="House 114, Bole" right={<Txt size={14.5} w="semi" c={color.link}>Change</Txt>} onPress={() => go.to('Details')} /><Row icon="truck" title="Tomorrow" sub="10:00 to 14:00" value={money(DELIVERY)} /></Group>
          <Facts rows={[['Products', money(goods)], ['Delivery', money(DELIVERY)]]} total={['Total, ETB', money(goods + DELIVERY)]} />
          <Buttons><Button label="Continue" onPress={() => payOrder(go, { ...cart })} /><Button kind="plain" label="Back to the shop" onPress={go.back} /></Buttons>
        </>
      ) : <><Card style={{ alignItems: 'center', gap: 10 }}><Bead icon="shopping-cart" size={64} /><Txt w="display" size={21}>Your cart is empty</Txt></Card><Button label="Back to the shop" onPress={() => go.fresh('Shop')} /></>}
    </Screen>
  );
}
export function Orders() {
  const go = useGo();
  const orders = useStore((s) => s.orders);
  const [tab, setTab] = useState<'way' | 'done' | 'back'>('way');
  return (
    <Screen title="My orders" onBack={go.back}>
      <Tabs value={tab} onChange={setTab} items={[['way', 'On the way'], ['done', 'Done'], ['back', 'Money back']]} />
      <Panel id={tab}>
        {tab === 'way' ? (orders.length ? orders.map((o) => (
          <Card key={o.id} style={{ gap: 14 }}>
            <Txt w="display" size={20}>{o.id}</Txt><Steps rows={[['Paid', `Today, ${o.time}`], ['Shop is packing', 'Now'], ['On the way', 'Waiting'], ['With you', 'Waiting']]} />
            <Facts bare rows={[...Object.entries(o.items).map(([id, n]) => [`${n} × ${product(id).name}`, money(product(id).price * n)] as [string, string]), ['Bring to', 'House 114, Bole']]} total={['Paid, ETB', money(o.total)]} />
          </Card>
        )) : <Card style={{ alignItems: 'center', gap: 10 }}><Bead icon="package" size={64} /><Txt w="display" size={21}>Nothing on the way</Txt><P center>Pay an order in the Shop and follow it here.</P></Card>) : null}
        {tab === 'done' ? <><Group><Row icon="package" title="Cotton shawl" sub="Came 12 Dec 2026" value="1,180.00" /><Row icon="package" title="Red lentils" sub="Came 28 Nov 2026" value="290.00" /></Group><Button label="Buy again" onPress={() => { set((s) => ({ cart: { ...s.cart, scarf: (s.cart.scarf ?? 0) + 1 } })); go.to('Cart'); }} /></> : null}
        {tab === 'back' ? <><Group><Row icon="rotate-ccw" title="Table lamp" sub="To Savings 000000812, 2 Dec 2026" chip={['info', 'Returned']} /></Group><P>The shop sends the money. It comes to the account you paid from.</P></> : null}
      </Panel>
      <Button kind="plain" label="Back to the shop" onPress={() => go.fresh('Shop')} />
    </Screen>
  );
}
