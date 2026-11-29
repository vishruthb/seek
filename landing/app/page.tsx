import Features from "@/components/Features";
import Footer from "@/components/Footer";
import Hero from "@/components/Hero";
import Install from "@/components/Install";
import Keybindings from "@/components/Keybindings";
import Nav from "@/components/Nav";
import Pipe from "@/components/Pipe";
import Providers from "@/components/Providers";
import Scrollback from "@/components/Scrollback";

export default function Page() {
  return (
    <>
      <Nav />
      <main>
        <Hero />
        <Scrollback />
        <Pipe />
        <Providers />
        <Features />
        <Keybindings />
        <Install />
      </main>
      <Footer />
    </>
  );
}
