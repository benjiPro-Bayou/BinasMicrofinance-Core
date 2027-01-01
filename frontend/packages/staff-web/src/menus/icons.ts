import {
  ArrowDownToLine, ArrowLeftRight, ArrowUpFromLine, AtSign, Banknote, Bell, BookOpen, Briefcase, Building, Calculator, Building2, CalendarCheck, CalendarRange, Car, ChartLine, ChartPie, CircleHelp, ClipboardList, Coins, CreditCard, Droplets, FileChartColumn, FileText, FilePlus, Gauge, Gift, GitCompare, Globe, GraduationCap,
  HandCoins, Hash, HeartPulse, History, House, Inbox, KeyRound, Landmark, LayoutGrid, Lightbulb, Link, ListTree, MapPin, MessageCircle, MessageSquare, Monitor, Moon, Package, Phone, PiggyBank, Plane, Plug, QrCode, Receipt, ScanLine, Settings, Shield, ShieldAlert, ShoppingBag, Smartphone, TriangleAlert, Tv, UserCog, UserPlus, Users, Vault, Wallet, Wifi,
  type LucideIcon,
} from 'lucide-react';

/** The pictures that an item of a menu can have. An app that does not know one shows a simple link. */
export const icons: Record<string, LucideIcon> = {
  ArrowDownToLine, ArrowLeftRight, ArrowUpFromLine, AtSign, Banknote, Bell, BookOpen, Briefcase, Building, Calculator, Building2, CalendarCheck, CalendarRange, Car, ChartLine, ChartPie, CircleHelp, ClipboardList, Coins, CreditCard, Droplets, FileChartColumn, FileText, FilePlus, Gauge, Gift, GitCompare, Globe, GraduationCap,
  HandCoins, Hash, HeartPulse, History, House, Inbox, KeyRound, Landmark, LayoutGrid, Lightbulb, Link, ListTree, MapPin, MessageCircle, MessageSquare, Monitor, Moon, Package, Phone, PiggyBank, Plane, Plug, QrCode, Receipt, ScanLine, Settings, Shield, ShieldAlert, ShoppingBag, Smartphone, TriangleAlert, Tv, UserCog, UserPlus, Users, Vault, Wallet, Wifi,
};
export const iconOf = (name: string) => icons[name] ?? Link;
