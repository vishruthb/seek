import Chats from "@/components/Chats";
import Context from "@/components/Context";
import Footer from "@/components/Footer";
import Hero from "@/components/Hero";
import Install from "@/components/Install";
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
        <Context />
        <Providers />
        <Chats />
        <Install />
      </main>
      <Footer />
    </>
  );
}
