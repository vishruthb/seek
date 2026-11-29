import Features from "@/components/Features";
import Footer from "@/components/Footer";
import Hero from "@/components/Hero";
import Install from "@/components/Install";
import Keybindings from "@/components/Keybindings";
import Nav from "@/components/Nav";
import Providers from "@/components/Providers";

export default function Page() {
  return (
    <>
      <Nav />
      <main>
        <Hero />
        <Features />
        <Providers />
        <Keybindings />
        <Install />
      </main>
      <Footer />
    </>
  );
}
