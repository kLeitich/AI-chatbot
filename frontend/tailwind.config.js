/** @type {import('tailwindcss').Config} */
module.exports = {
  content: [
    './app/**/*.{js,jsx,ts,tsx}',
    './components/**/*.{js,jsx,ts,tsx}',
    './pages/**/*.{js,jsx,ts,tsx}',
  ],
  theme: {
    extend: {
      colors: {
        cobalt: {
          DEFAULT: '#304BFF',
          50: '#EEF1FF',
          100: '#DCE3FF',
          200: '#BECBFF',
          500: '#304BFF',
          600: '#243CE0',
          700: '#1D31B8',
          900: '#111D6E',
        },
        snow: '#F5F5F0',
        lime: {
          accent: '#D6FF3D',
          soft: '#ECFCCB',
        },
        ink: '#171923',
        slatetext: '#707582',
        hairline: '#E6E7EB',
      },
      fontFamily: {
        sans: ['"Plus Jakarta Sans"', 'Inter', 'system-ui', '-apple-system', 'sans-serif'],
      },
      boxShadow: {
        card: '0 1px 2px rgba(23, 25, 35, 0.04), 0 4px 12px rgba(23, 25, 35, 0.03)',
        elevated: '0 10px 30px -10px rgba(23, 25, 35, 0.12)',
      },
    },
  },
  plugins: [],
}
